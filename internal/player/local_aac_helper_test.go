package player

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	faad2 "github.com/llehouerou/go-faad2"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/player/faadproc"
)

// helperFAAD points the decoder factories at the production helper process.
func helperFAAD(t *testing.T) {
	adts, mp4 := newADTSDecoder, newMP4Decoder
	newADTSDecoder, newMP4Decoder = newFAADDecoder, newFAADDecoder
	t.Cleanup(func() { newADTSDecoder, newMP4Decoder = adts, mp4 })
}

// failingFAAD fails one Decode call with err: a helper that was killed, or a
// frame that FAAD2 could not decode.
type failingFAAD struct {
	faadDecoder
	at    int
	err   error
	calls int
}

func (d *failingFAAD) Decode(ctx context.Context, frame []byte) ([]int16, error) {
	d.calls++
	if d.calls == d.at {
		return nil, d.err
	}
	return d.faadDecoder.Decode(ctx, frame)
}

func failingOnSecondDecode(failure error) func(context.Context) (faadDecoder, error) {
	return func(ctx context.Context) (faadDecoder, error) {
		dec, err := inProcessFAAD(ctx)
		if err != nil {
			return nil, err
		}
		return &failingFAAD{faadDecoder: dec, at: 2, err: failure}, nil
	}
}

// The helper process, a copy of this binary, decodes HE-AAC packets.
func TestFAADHelperProcessDecodes(t *testing.T) {
	helperFAAD(t)
	codec, err := newFAADCodec(testADTSPackets(t))
	if err != nil {
		t.Fatal(err)
	}
	defer codec.Close()
	// The first packet only primes the decoder, so decode a few.
	var samples int
	for i := 0; i < 8; i++ {
		pcm, err := codec.Decode(nil, testADTSPacket(t, i))
		if err != nil {
			t.Fatal(err)
		}
		samples += len(pcm)
	}
	if samples == 0 {
		t.Fatal("helper decoded no samples")
	}
}

// HE-AAC inside MP4 opens through the helper process.
func TestFAADHelperProcessOpensMP4(t *testing.T) {
	helperFAAD(t)
	_, raw, err := openLocal("testdata/seek-he.m4a")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if n, err := raw.Read(make([]float32, 4096)); n == 0 {
		t.Fatalf("read %d samples: %v", n, err)
	}
}

// A decoder that stops answering fails the open instead of freezing the
// process. FAAD2's loop cannot be cancelled where it runs, so the helper is
// killed; before the helper existed, the reported file's second frame spun in
// this process and blocked the next collection until the application froze.
func TestStalledFAADFailsOpen(t *testing.T) {
	helperFAAD(t)
	t.Setenv(envStallHelper, "1")
	timeout := faadproc.Timeout
	faadproc.Timeout = 200 * time.Millisecond
	defer func() { faadproc.Timeout = timeout }()
	path := filepath.Join(t.TempDir(), "seek-he.aac")
	if err := os.WriteFile(path, testAudio(t, "seek-he.aac"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openLocal(path); !errors.Is(err, faadproc.ErrStalled) {
		t.Fatalf("stalled decoder: %v", err)
	}
	// A collection still completes, which it could not while a decoder spun in
	// this process.
	runtime.GC()
}

// A library file whose decoder is lost while it plays is reported as
// interrupted. The MP4 decoder skips packets that fail to decode, so without
// the record the song would end as if it had finished.
func TestLostFAADInterruptsPlayback(t *testing.T) {
	factory := newMP4Decoder
	newMP4Decoder = failingOnSecondDecode(fmt.Errorf("%w: %w", faadproc.ErrGone, faadproc.ErrStalled))
	t.Cleanup(func() { newMP4Decoder = factory })
	path := filepath.Join(t.TempDir(), "seek-he.m4a")
	if err := os.WriteFile(path, testAudio(t, "seek-he.m4a"), 0600); err != nil {
		t.Fatal(err)
	}
	posts, p := newLoadPlayer(t, nil)
	p.LocalPath = func(int64) string { return path }
	p.PlayTemporary(netease.Track{ID: 1, LocalID: 1}, nil)
	pump(t, posts, "the interruption", func() bool { return p.Err() != "" })
	if p.Playing() {
		t.Fatal("still playing after the decoder was lost")
	}
}

// A frame FAAD2 cannot decode is skipped and the song still ends normally:
// only a decoder that is gone is recorded as a failure.
func TestUndecodableFrameEndsMP4Normally(t *testing.T) {
	factory := newMP4Decoder
	newMP4Decoder = failingOnSecondDecode(faad2.ErrDecodeFailed)
	t.Cleanup(func() { newMP4Decoder = factory })
	_, raw, err := openLocal("testdata/seek-he.m4a")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	buf := make([]float32, 4096)
	for {
		n, err := raw.Read(buf)
		if n == 0 && err != nil {
			break
		}
	}
	if err := raw.cut(); err != nil {
		t.Fatalf("song reported as interrupted: %v", err)
	}
}
