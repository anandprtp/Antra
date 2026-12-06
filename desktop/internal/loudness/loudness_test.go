package loudness

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
)

func sine(rate int, secs, freq, dbfs float64) []float32 {
	n := int(float64(rate) * secs)
	amp := math.Pow(10, dbfs/20)
	s := make([]float32, n)
	for i := range s {
		s[i] = float32(amp * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)))
	}
	return s
}

func lufs(t *testing.T, m Measure) float64 {
	t.Helper()
	v, ok := Integrated(m)
	if !ok {
		t.Fatal("no loudness")
	}
	return v
}

func TestKWeightingReference(t *testing.T) {
	for _, rate := range []int{44100, 48000, 96000} {
		s := sine(rate, 5, 997, -20)
		st := lufs(t, FromPCM([][]float32{s, s}, rate))
		if math.Abs(st+20) > 0.05 {
			t.Errorf("%d Hz stereo = %.3f LUFS, want -20.0", rate, st)
		}
		mono := lufs(t, FromPCM([][]float32{s}, rate))
		if d := st - mono; math.Abs(d-3.0103) > 0.05 {
			t.Errorf("%d Hz mono is %.3f LU below stereo, want 3", rate, d)
		}
	}
}

func TestGating(t *testing.T) {
	rate := 48000
	if _, ok := Integrated(FromPCM([][]float32{make([]float32, rate*3)}, rate)); ok {
		t.Error("silence must give ok=false")
	}
	loud := sine(rate, 30, 997, -20)
	base := lufs(t, FromPCM([][]float32{loud, loud}, rate))
	tail := append(append([]float32{}, loud...), sine(rate, 5, 997, -45)...) // 25 LU below, above -70
	got := lufs(t, FromPCM([][]float32{tail, tail}, rate))
	if math.Abs(got-base) > 0.03 {
		t.Errorf("quiet tail moved the result: %.3f vs %.3f", got, base)
	}
}

func TestAlbumIsUnionNotAverage(t *testing.T) {
	rate := 48000
	a, b := sine(rate, 10, 997, -10), sine(rate, 30, 997, -24)
	ma, mb := FromPCM([][]float32{a, a}, rate), FromPCM([][]float32{b, b}, rate)
	album, ok := Integrated(ma, mb)
	if !ok {
		t.Fatal("no album loudness")
	}
	mean := (lufs(t, ma) + lufs(t, mb)) / 2
	if math.Abs(album-mean) < 1 {
		t.Fatalf("album %.2f looks like the mean %.2f", album, mean)
	}
	// energy-weighted: 10 s at -10, 30 s at -24 (the relative gate sits 10 LU under the union, so both count)
	e := (10*math.Pow(10, -1.0) + 30*math.Pow(10, -2.4)) / 40
	if math.Abs(album-10*math.Log10(e)) > 0.15 {
		t.Errorf("album %.2f, want about %.2f", album, 10*math.Log10(e))
	}
}

func TestGain(t *testing.T) {
	if Gain(-20) != 2 || Gain(-18) != 0 {
		t.Error("gain is -18 - lufs")
	}
}

func wavBytes(rate, ch int, ext bool, pcm []float32) []byte {
	var b bytes.Buffer
	fmtLen := 16
	if ext {
		fmtLen = 40
	}
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(0xFFFFFFFF))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(fmtLen))
	tag := uint16(3)
	if ext {
		tag = 0xFFFE
	}
	binary.Write(&b, binary.LittleEndian, tag)
	binary.Write(&b, binary.LittleEndian, uint16(ch))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*ch*4))
	binary.Write(&b, binary.LittleEndian, uint16(ch*4))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	if ext {
		binary.Write(&b, binary.LittleEndian, uint16(22))
		binary.Write(&b, binary.LittleEndian, uint16(32))
		binary.Write(&b, binary.LittleEndian, uint32(3))
		binary.Write(&b, binary.LittleEndian, uint16(3)) // sub-format GUID starts with the tag
		b.Write(make([]byte, 14))
	}
	b.WriteString("LIST")
	binary.Write(&b, binary.LittleEndian, uint32(5)) // odd size: padded
	b.Write([]byte("abcde\x00"))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(0xFFFFFFFF))
	for i := 0; i < len(pcm); i++ {
		binary.Write(&b, binary.LittleEndian, math.Float32bits(pcm[i]))
	}
	b.Write([]byte{1, 2}) // trailing partial frame is ignored
	return b.Bytes()
}

func TestWAVParsingMatchesFromPCM(t *testing.T) {
	rate := 44100
	l, r := sine(rate, 3, 440, -18), sine(rate, 3, 1500, -26)
	inter := make([]float32, 0, len(l)*2)
	for i := range l {
		inter = append(inter, l[i], r[i])
	}
	want := FromPCM([][]float32{l, r}, rate)
	for _, ext := range []bool{false, true} {
		got, err := measureWAV(bytes.NewReader(wavBytes(rate, 2, ext, inter)))
		if err != nil {
			t.Fatalf("ext=%v: %v", ext, err)
		}
		if len(got.Blocks) != len(want.Blocks) || math.Abs(lufs(t, got)-lufs(t, want)) > 1e-9 || got.Peak != want.Peak {
			t.Errorf("ext=%v: wav result differs from FromPCM", ext)
		}
	}
	if _, err := measureWAV(strings.NewReader("not a wav file at all")); err == nil {
		t.Error("garbage must be an error")
	}
}

var integratedRe = regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`)

func ebur128Reference(t *testing.T, ff, file string) float64 {
	t.Helper()
	out, _ := exec.Command(ff, "-hide_banner", "-nostats", "-nostdin", "-i", file, "-af", "ebur128", "-f", "null", "-").CombinedOutput()
	m := integratedRe.FindAllStringSubmatch(string(out), -1)
	if len(m) == 0 {
		t.Fatalf("no ebur128 summary: %s", out)
	}
	v, _ := strconv.ParseFloat(m[len(m)-1][1], 64)
	return v
}

func TestAnalyseMatchesEbur128(t *testing.T) { // ffmpeg
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if out, _ := exec.Command(ff, "-hide_banner", "-filters").Output(); !strings.Contains(string(out), "ebur128") {
		t.Skip("this ffmpeg has no ebur128 filter")
	}
	dir := t.TempDir()
	fixtures := map[string][]string{
		"stereo44.flac": {"-filter_complex",
			"sine=f=220:d=4:r=44100,volume=-18dB[a];sine=f=1500:d=4:r=44100,volume=-26dB[b];[a][b]amerge=inputs=2"},
		"gated48.flac": {"-filter_complex",
			"sine=f=330:d=3:r=48000,volume=-14dB[a];sine=f=2000:d=3:r=48000,volume=-45dB[b];[a][b]concat=n=2:v=0:a=1,aformat=channel_layouts=stereo"},
	}
	for name, args := range fixtures {
		path := filepath.Join(dir, name)
		a := append([]string{"-y", "-hide_banner", "-v", "error"}, args...)
		a = append(a, path)
		if out, err := exec.Command(ff, a...).CombinedOutput(); err != nil {
			t.Skipf("cannot build fixture %s: %v %s", name, err, out)
		}
		m, err := Analyse(context.Background(), ff, path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := Integrated(m)
		want := ebur128Reference(t, ff, path)
		if !ok || math.Abs(got-want) > 0.1 {
			t.Errorf("%s: got %.2f ok=%v, ebur128 says %.1f", name, got, ok, want)
		}
		if m.Peak <= 0 || m.Peak > 1 {
			t.Errorf("%s: peak %v", name, m.Peak)
		}
	}
	if _, err := Analyse(context.Background(), ff, filepath.Join(dir, "missing.flac")); err == nil {
		t.Error("a missing file must error")
	}
}
