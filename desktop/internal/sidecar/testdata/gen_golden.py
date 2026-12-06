"""Regenerates the *.golden files from the real Python sidecars.py.

Usage: python gen_golden.py <path to the public Antra checkout>
Run it with that checkout as the working directory's import root; it imports
only antra.utils.sidecars from the public tree. Inputs mirror sidecar_test.go.
"""
import sys, types
from pathlib import Path
from datetime import datetime, timezone

sys.path.insert(0, sys.argv[1])
from antra.utils import sidecars as S

OUT = Path(__file__).resolve().parent
when = datetime(2026, 1, 2, 3, 4, 5, tzinfo=timezone.utc)


def T(**k):
    d = dict(title=None, artists=[], album=None, album_artists=[], track_number=None, disc_number=None,
             duration_ms=None, isrc=None, release_year=None, genres=[], label=None, upc=None, release_date=None,
             is_explicit=None, composer=None, playlist_name=None, request_kind=None, total_tracks=None,
             total_discs=None, playlist_position=None)
    d.update(k)
    return types.SimpleNamespace(**d)


def put(name, text, crlf):
    (OUT / (name + ".golden")).write_bytes((text.replace("\n", "\r\n") if crlf else text).encode())


common = dict(album="Album", album_artists=["Artist"], release_year=2020, genres=["Rock", "Pop"], label="Lab",
              upc="123", release_date="2020-05-01", request_kind="album", total_tracks=3, total_discs=1)
A = [(T(title="Intro", artists=["Artist"], track_number=1, disc_number=1, duration_ms=61000, isrc="USABC1234567",
        is_explicit=True, composer="C", **common), Path("Album Dir/01 - Intro.flac")),
     (T(title='Two "Q"', artists=["Artist", "Guest"], track_number=2, disc_number=1, duration_ms=200000,
        is_explicit=False, **common), Path("Album Dir/02 - Two.flac")),
     (T(title="Five", artists=["Artist"], track_number=5, disc_number=1, duration_ms=180500,
        isrc="us-abc-12-34567", **common), Path("Album Dir/05 - Five.m4a"))]
put("a.cue", S.build_cue(A, 1, 1), True)
put("a.nfo", S.build_nfo(A, "FLAC 24-bit", when), True)
put("a.json", S.build_json(A, "FLAC 24-bit", when), False)

c2 = dict(common, total_tracks=2, total_discs=2)
B = [(T(title="D1", artists=["Artist"], track_number=1, disc_number=1, duration_ms=3500000, **c2), Path("B Dir/101.flac")),
     (T(title="D2", artists=["Artist"], track_number=1, disc_number=2, duration_ms=500, **c2), Path("B Dir/201.flac"))]
put("b.nfo", S.build_nfo(B, "", when), True)
put("b.disc2.cue", S.build_cue([B[1]], 2, 2), True)
put("b.json", S.build_json(B, "", when), False)

# C: a track that states almost nothing (title and album are required strings, "" here)
C = [(T(title="", artists=[], album=""), Path("C Dir/c.flac"))]
put("c.cue", S.build_cue(C, 1, 1), True)
put("c.nfo", S.build_nfo(C, "", when), True)
put("c.json", S.build_json(C, "", when), False)
