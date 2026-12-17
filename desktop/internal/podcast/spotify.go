package podcast

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/secrets"
)

type spImg struct {
	Sources []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"sources"`
}

func (im spImg) best() string {
	best, w := "", -1
	for _, s := range im.Sources {
		if u := httpsOnly(s.URL); u != "" && s.Width > w {
			best, w = u, s.Width
		}
	}
	return best
}

type spShow struct {
	Typename  string `json:"__typename"`
	Name      string `json:"name"`
	Publisher struct {
		Name string `json:"name"`
	} `json:"publisher"`
	CoverArt spImg `json:"coverArt"`
}

type spEp struct {
	Typename string `json:"__typename"`
	Name     string `json:"name"`
	URI      string `json:"uri"`
	Duration struct {
		TotalMilliseconds int `json:"totalMilliseconds"`
	} `json:"duration"`
	ReleaseDate struct {
		IsoString string `json:"isoString"`
	} `json:"releaseDate"`
	CoverArt  spImg `json:"coverArt"`
	PodcastV2 struct {
		Data spShow `json:"data"`
	} `json:"podcastV2"`
}

func (e spEp) id() string { return strings.TrimPrefix(e.URI, "spotify:episode:") }

// query asks the anonymous instance first and the user's when that fails (C7-R6: whether
// anonymous Spotify answers the podcast ops is unverified).
func (d Deps) query(ctx context.Context, op string, vars map[string]any, out any) error {
	var err error = errors.New("spotify: no client")
	for _, s := range []*meta.Spotify{d.Spotify, d.User} {
		if s == nil {
			continue
		}
		if err = s.Query(ctx, op, vars, out, meta.QueryOpts{}); err == nil {
			return nil
		}
	}
	return err
}

// spotifyTrack turns a Spotify episode into a track: from the public feed when one matches,
// else marked for the Spotify path (nil when no user is connected).
func (d Deps) spotifyTrack(e spEp, show, pub string, feeds [][]episode) *meta.Track {
	ep := episode{title: e.Name, date: day(e.ReleaseDate.IsoString), durMs: e.Duration.TotalMilliseconds, art: e.CoverArt.best()}
	if hit := matchOne(feeds, ep.title, ep.date, ep.durMs); hit != nil {
		ep.audio, ep.guid = hit.audio, hit.guid
	} else if d.User == nil {
		return nil
	}
	t := toTrack(ep, show, pub, "")
	if ep.audio == "" {
		t.Podcast.SpotifyID = e.id()
	}
	return &t
}

func (d Deps) spotifyEpisode(ctx context.Context, id string) (meta.Release, error) {
	var v struct {
		EpisodeUnionV2 spEp `json:"episodeUnionV2"`
	}
	if err := d.query(ctx, "getEpisodeOrChapter", map[string]any{"uri": "spotify:episode:" + id}, &v); err != nil {
		return meta.Release{}, err
	}
	e := v.EpisodeUnionV2
	if e.Typename != "Episode" {
		return meta.Release{}, errors.New("Spotify does not know this episode")
	}
	show, pub := e.PodcastV2.Data.Name, e.PodcastV2.Data.Publisher.Name
	feeds, _ := d.feedFor(ctx, show, pub) // no feed is not an error: the Spotify path may still serve it
	t := d.spotifyTrack(e, show, pub, feeds)
	if t == nil {
		return meta.Release{}, ErrNeedsSpotify
	}
	return meta.Release{Title: show, Artist: pub, ArtURL: t.ArtURL, Date: t.ReleaseDate, Tracks: []meta.Track{*t}}, nil
}

// spotifyShow loads the newest 500 episodes of a show.
func (d Deps) spotifyShow(ctx context.Context, id string) (meta.Release, error) {
	var r meta.Release
	var all []spEp
	pub, total := "", -1
	for len(all) < maxEpisodes && (total < 0 || len(all) < total) {
		var v struct {
			Pod struct {
				spShow
				EpisodesV2 struct {
					TotalCount int `json:"totalCount"`
					Items      []struct {
						Entity struct {
							spEp
							Data *spEp `json:"data"`
						} `json:"entity"`
					} `json:"items"`
				} `json:"episodesV2"`
			} `json:"podcastUnionV2"`
		}
		vars := map[string]any{"uri": "spotify:show:" + id, "offset": len(all), "limit": 50}
		if err := d.query(ctx, "queryPodcastEpisodes", vars, &v); err != nil {
			if len(all) == 0 {
				return r, err
			}
			r.Truncated, r.Note = true, "Spotify stopped answering; only part of the show is listed."
			break
		}
		if v.Pod.Typename != "Podcast" {
			return r, errors.New("Spotify does not know this show")
		}
		r.Title, r.ArtURL, pub, total = v.Pod.Name, v.Pod.CoverArt.best(), v.Pod.Publisher.Name, v.Pod.EpisodesV2.TotalCount
		if len(v.Pod.EpisodesV2.Items) == 0 {
			break
		}
		for _, it := range v.Pod.EpisodesV2.Items {
			e := it.Entity.spEp
			if it.Entity.Data != nil {
				e = *it.Entity.Data
			}
			if e.Typename == "Episode" && e.id() != "" {
				all = append(all, e)
			}
		}
	}
	if total > maxEpisodes && !r.Truncated {
		r.Truncated, r.Note = true, fmt.Sprintf("Only the newest %d episodes are listed.", maxEpisodes)
	}
	r.Artist = pub
	feeds, _ := d.feedFor(ctx, r.Title, pub)
	missing := 0
	for _, e := range all {
		if t := d.spotifyTrack(e, r.Title, pub, feeds); t != nil {
			r.Tracks = append(r.Tracks, *t)
		} else {
			missing++
		}
	}
	if len(r.Tracks) == 0 && missing > 0 {
		return r, ErrNeedsSpotify
	}
	if missing > 0 {
		r.Truncated = true
		r.Note = strings.TrimSpace(r.Note + fmt.Sprintf(" %d episodes are not in the public feed and need your Spotify account (My Library → Connect).", missing))
	}
	return r, nil
}

// userClient carries the user's bearer: spclient hosts only, no redirect to another host.
func (d Deps) userClient() *http.Client {
	base := d.http()
	allowed := []string{"gue1-spclient.spotify.com", "spclient.wg.spotify.com"}
	if u, err := url.Parse(d.SPClient); d.SPClient != "" && err == nil {
		allowed = append(allowed, u.Scheme+"://"+u.Host)
	}
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c := *base
	c.Transport = secrets.HostGuard(rt, allowed...)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
			return errors.New("redirect refused for a request with credentials")
		}
		return nil
	}
	return &c
}

// resolveSpotify is the podcast.py path: track-playback -> highest bitrate MP4 file -> storage-resolve.
// shortcut: the legacy metadata/4 fallback of podcast.py is not ported; add it if track-playback stops answering.
func (d Deps) resolveSpotify(ctx context.Context, id string) (string, error) {
	tok, err := d.User.Token(ctx)
	if err != nil {
		return "", err
	}
	c, base := d.userClient(), or(d.SPClient, spclientBase)
	hdr := http.Header{"Authorization": {"Bearer " + tok}, "App-Platform": {"WebPlayer"}, "Accept": {"application/json"}}
	uri := "spotify:episode:" + id
	var pb struct {
		Media map[string]struct {
			Item struct {
				Manifest struct {
					Files []struct {
						FileID  string `json:"file_id"`
						Format  any    `json:"format"`
						Avg     int    `json:"average_bitrate"`
						Bitrate int    `json:"bitrate"`
					} `json:"file_ids_mp4"`
				} `json:"manifest"`
			} `json:"item"`
		} `json:"media"`
	}
	q := url.Values{"manifestFileFormat": {"file_ids_mp4", "manifest_ids_video"}}
	if err := getJSON(ctx, c, base+"/track-playback/v1/media/"+url.PathEscape(uri)+"?"+q.Encode(), hdr, &pb); err != nil {
		return "", fmt.Errorf("spotify playback: %w", err)
	}
	fileID, format, best := "", "10", -1
	for _, f := range pb.Media[uri].Item.Manifest.Files {
		br := f.Avg
		if br == 0 {
			br = f.Bitrate
		}
		if f.FileID != "" && br > best {
			fileID, best = f.FileID, br
			if f.Format != nil {
				format = fmt.Sprint(f.Format)
			}
		}
	}
	if fileID == "" {
		return "", errors.New("Spotify has no audio file for this episode")
	}
	var rs struct {
		CDN []string `json:"cdnurl"`
	}
	q = url.Values{"version": {"10000000"}, "product": {"9"}, "platform": {"39"}, "alt": {"json"}}
	p := "/storage-resolve/v2/files/audio/interactive/" + url.PathEscape(format) + "/" + url.PathEscape(fileID) + "?" + q.Encode()
	if err := getJSON(ctx, c, base+p, hdr, &rs); err != nil {
		return "", fmt.Errorf("spotify storage-resolve: %w", err)
	}
	if len(rs.CDN) == 0 {
		return "", errors.New("Spotify returned no download address")
	}
	return rs.CDN[0], nil
}
