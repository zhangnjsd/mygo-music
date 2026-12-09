package faadproc

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	faad2 "github.com/llehouerou/go-faad2"
)

// The decoder in the helper reports the same errors as the in-process decoder.
func TestDecoderMirrorsDecoderErrors(t *testing.T) {
	dial := Dial
	Dial = loopback
	t.Cleanup(func() { Dial = dial })
	dec, err := NewDecoder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dec.Decode(t.Context(), []byte{1}); !errors.Is(err, faad2.ErrNotInitialized) {
		t.Fatalf("decode before initialization: %v", err)
	}
	if err := dec.Init(t.Context(), nil); !errors.Is(err, faad2.ErrInvalidConfig) {
		t.Fatalf("empty configuration: %v", err)
	}
	// AAC-LC at 44.1 kHz.
	if err := dec.Init(t.Context(), []byte{0x12, 0x08}); err != nil {
		t.Fatal(err)
	}
	if dec.SampleRate() != 44100 || dec.Channels() == 0 {
		t.Fatalf("decoder reports %d Hz and %d channels", dec.SampleRate(), dec.Channels())
	}
	if _, err := dec.Decode(t.Context(), nil); !errors.Is(err, faad2.ErrEmptyFrame) {
		t.Fatalf("empty frame: %v", err)
	}
	if _, err := dec.Decode(t.Context(), make([]byte, 64)); !errors.Is(err, faad2.ErrDecodeFailed) {
		t.Fatalf("undecodable frame: %v", err)
	}
	if err := dec.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := dec.Decode(t.Context(), []byte{1}); !errors.Is(err, faad2.ErrDecoderClosed) {
		t.Fatalf("decode after close: %v", err)
	}
}

// A helper that accepts a request and never answers it fails the request at
// the deadline instead of leaving the caller blocked forever.
func TestStalledHelperFailsRequest(t *testing.T) {
	dial, timeout := Dial, Timeout
	Dial = func() (Transport, error) {
		parent, child := net.Pipe()
		go io.Copy(io.Discard, child)
		return Transport{In: parent, Out: parent, Stop: func(bool) error {
			parent.Close()
			child.Close()
			return nil
		}}, nil
	}
	Timeout = 50 * time.Millisecond
	t.Cleanup(func() { Dial, Timeout = dial, timeout })
	dec, err := NewDecoder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := dec.Init(t.Context(), []byte{0x12, 0x08}); !errors.Is(err, ErrStalled) || !errors.Is(err, ErrGone) {
		t.Fatalf("stalled initialization: %v", err)
	}
	if _, err := dec.Decode(t.Context(), []byte{1}); !errors.Is(err, ErrStalled) {
		t.Fatalf("decode after a stall: %v", err)
	}
	if err := dec.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A helper that exits before answering is reported rather than waited for.
func TestExitedHelperFailsRequest(t *testing.T) {
	dial := Dial
	Dial = func() (Transport, error) {
		parent, child := net.Pipe()
		child.Close()
		return Transport{In: parent, Out: parent, Stop: func(bool) error { return parent.Close() }}, nil
	}
	t.Cleanup(func() { Dial = dial })
	dec, err := NewDecoder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := dec.Init(t.Context(), []byte{0x12, 0x08}); !errors.Is(err, ErrGone) {
		t.Fatalf("initialization without a helper: %v", err)
	}
	if err := dec.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func loopback() (Transport, error) {
	parent, child := net.Pipe()
	go func() {
		defer child.Close()
		Serve(child, child)
	}()
	return Transport{In: parent, Out: parent, Stop: func(bool) error { return parent.Close() }}, nil
}
