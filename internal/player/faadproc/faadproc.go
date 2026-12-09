// Package faadproc runs FAAD2 decoders in a helper process.
//
// FAAD2 is compiled to WebAssembly and run by wazero without context
// termination, so a decode that loops cannot be cancelled: a goroutine inside
// compiled code is never preempted, and the next garbage collection blocks in
// stop-the-world until the whole application freezes. Some HE-AAC files do
// this on their second frame. A helper process keeps that loop out of this
// process: every request has a deadline, and a helper that misses it is killed
// and reported as an ordinary decoding failure.
package faadproc

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	faad2 "github.com/llehouerou/go-faad2"
)

// envHelper marks a process that was started to serve decoder requests.
const envHelper = "MYGO_MUSIC_FAAD_HELPER"

// Timeout bounds one request to a helper. A frame decodes in about a
// millisecond once the helper is running, so a request this slow is a decoder
// that stopped making progress. It also covers a helper that is still starting.
var Timeout = 3 * time.Second

// ErrStalled reports a helper that did not answer a request in time.
var ErrStalled = errors.New("faad2: decoder stopped responding")

// ErrGone reports a decoder that can no longer be used: its helper stalled,
// went away or was cancelled. Every later request fails with the same error.
var ErrGone = errors.New("faad2: decoder is gone")

// A request is an operation byte, a big-endian length and a payload. A reply
// is a status byte, a big-endian length and a payload.
const (
	opInit   = 1
	opDecode = 2
	opClose  = 3
)

const (
	statusOK = iota
	statusInvalidConfig
	statusDecodeFailed
	statusOutOfMemory
	statusNotInitialized
	statusDecoderClosed
	statusEmptyFrame
	statusFailed
)

// maxFrame bounds a payload so a broken helper cannot exhaust memory.
const maxFrame = 1 << 20

// sentinels maps a reply status back to the error the in-process decoder
// returns for it.
var sentinels = [...]error{
	statusInvalidConfig:  faad2.ErrInvalidConfig,
	statusDecodeFailed:   faad2.ErrDecodeFailed,
	statusOutOfMemory:    faad2.ErrOutOfMemory,
	statusNotInitialized: faad2.ErrNotInitialized,
	statusDecoderClosed:  faad2.ErrDecoderClosed,
	statusEmptyFrame:     faad2.ErrEmptyFrame,
}

// Transport is a connection to one helper: requests are written to In, replies
// are read from Out, and Stop releases the helper, killing it when asked.
type Transport struct {
	In   io.WriteCloser
	Out  io.ReadCloser
	Stop func(kill bool) error
}

// Dial starts a helper. Tests replace it with an in-process connection.
var Dial = DialProcess

// DialProcess starts a helper as a copy of this executable, which serves
// decoder requests when the environment marks it as one.
func DialProcess() (Transport, error) {
	exe, err := os.Executable()
	if err != nil {
		return Transport{}, err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), envHelper+"=1")
	cmd.Stderr = os.Stderr
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return Transport{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return Transport{}, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return Transport{}, err
	}
	return Transport{In: in, Out: out, Stop: func(kill bool) error {
		if kill {
			_ = cmd.Process.Kill()
		}
		in.Close()
		return cmd.Wait()
	}}, nil
}

// Helper reports whether this process was started to serve decoder requests.
func Helper() bool {
	return os.Getenv(envHelper) != ""
}

// Serve answers decoder requests read from r by writing replies to w. It
// returns when the parent closes r or asks the decoder to close.
func Serve(r io.Reader, w io.Writer) error {
	dec, err := faad2.NewDecoder(context.Background())
	if err != nil {
		return err
	}
	defer dec.Close(context.Background())
	in := bufio.NewReader(r)
	for {
		op, payload, err := readFrame(in)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch op {
		case opInit:
			err = serveInit(w, dec, payload)
		case opDecode:
			err = serveDecode(w, dec, payload)
		case opClose:
			return writeFrame(w, statusOK, nil)
		default:
			return fmt.Errorf("faadproc: unknown request %d", op)
		}
		if err != nil {
			return err
		}
	}
}

func serveInit(w io.Writer, dec *faad2.Decoder, config []byte) error {
	if err := dec.Init(context.Background(), config); err != nil {
		return writeFrame(w, statusOf(err), []byte(err.Error()))
	}
	reply := make([]byte, 5)
	binary.BigEndian.PutUint32(reply, dec.SampleRate())
	reply[4] = dec.Channels()
	return writeFrame(w, statusOK, reply)
}

func serveDecode(w io.Writer, dec *faad2.Decoder, frame []byte) error {
	pcm, err := dec.Decode(context.Background(), frame)
	if err != nil {
		return writeFrame(w, statusOf(err), []byte(err.Error()))
	}
	out := make([]byte, 2*len(pcm))
	for i, sample := range pcm {
		binary.LittleEndian.PutUint16(out[2*i:], uint16(sample))
	}
	return writeFrame(w, statusOK, out)
}

// statusOf classifies a decoder error so the parent can rebuild the sentinel
// the in-process decoder would have returned.
func statusOf(err error) byte {
	if err == nil {
		return statusOK
	}
	for status, sentinel := range sentinels {
		if errors.Is(err, sentinel) {
			return byte(status)
		}
	}
	return statusFailed
}

func errorOf(status byte, message string) error {
	if int(status) >= len(sentinels) || sentinels[status] == nil {
		return errors.New(message)
	}
	return fmt.Errorf("%s: %w", message, sentinels[status])
}

func writeFrame(w io.Writer, head byte, payload []byte) error {
	header := make([]byte, 5)
	header[0] = head
	binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
	if _, err := w.Write(header); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > maxFrame {
		return 0, nil, fmt.Errorf("faadproc: frame of %d bytes is too large", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return header[0], payload, nil
}

// Decoder is a FAAD2 decoder that lives in a helper process. Its methods
// mirror the in-process decoder the helper runs.
type Decoder struct {
	mu       sync.Mutex
	conn     Transport
	rate     uint32
	channels uint8
	ready    bool
	closed   bool
	gone     error
}

// NewDecoder starts a helper for one decoder.
func NewDecoder(_ context.Context) (*Decoder, error) {
	conn, err := Dial()
	if err != nil {
		return nil, err
	}
	return &Decoder{conn: conn}, nil
}

// Init initializes the decoder with an AudioSpecificConfig.
func (d *Decoder) Init(ctx context.Context, config []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return faad2.ErrDecoderClosed
	}
	if d.gone != nil {
		return d.gone
	}
	if len(config) == 0 {
		return faad2.ErrInvalidConfig
	}
	reply, err := d.request(ctx, opInit, config)
	if err != nil {
		return err
	}
	if len(reply) != 5 {
		return d.lost(errors.New("faad2: malformed initialization reply"))
	}
	d.rate = binary.BigEndian.Uint32(reply)
	d.channels = reply[4]
	d.ready = true
	return nil
}

// Decode decodes a single AAC frame and returns interleaved 16-bit PCM.
func (d *Decoder) Decode(ctx context.Context, frame []byte) ([]int16, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, faad2.ErrDecoderClosed
	}
	if d.gone != nil {
		return nil, d.gone
	}
	if !d.ready {
		return nil, faad2.ErrNotInitialized
	}
	if len(frame) == 0 {
		return nil, faad2.ErrEmptyFrame
	}
	reply, err := d.request(ctx, opDecode, frame)
	if err != nil {
		return nil, err
	}
	pcm := make([]int16, len(reply)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(reply[2*i:]))
	}
	return pcm, nil
}

// SampleRate returns the decoder's sample rate, or 0 before initialization.
func (d *Decoder) SampleRate() uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rate
}

// Channels returns the decoder's channel count, or 0 before initialization.
func (d *Decoder) Channels() uint8 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.channels
}

// Close stops the helper. A helper that already failed or stalled is gone.
func (d *Decoder) Close(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	if d.gone != nil {
		return nil
	}
	if _, err := d.request(ctx, opClose, nil); err != nil {
		return nil
	}
	d.conn.Stop(false)
	return nil
}

// request sends one request and waits for its reply. A helper that misses the
// deadline is killed, because the call it is stuck in cannot be cancelled.
func (d *Decoder) request(ctx context.Context, op byte, payload []byte) ([]byte, error) {
	if err := writeFrame(d.conn.In, op, payload); err != nil {
		return nil, d.lost(err)
	}
	type reply struct {
		status byte
		body   []byte
		err    error
	}
	answered := make(chan reply, 1)
	go func() {
		status, body, err := readFrame(d.conn.Out)
		answered <- reply{status, body, err}
	}()
	timer := time.NewTimer(Timeout)
	defer timer.Stop()
	select {
	case r := <-answered:
		if r.err != nil {
			if errors.Is(r.err, io.EOF) {
				r.err = errors.New("faad2: decoder helper exited before answering")
			}
			return nil, d.lost(r.err)
		}
		if r.status != statusOK {
			return nil, errorOf(r.status, string(r.body))
		}
		return r.body, nil
	case <-timer.C:
		return nil, d.lost(ErrStalled)
	case <-ctx.Done():
		return nil, d.lost(ctx.Err())
	}
}

// lost gives up on a helper that failed in a way it cannot recover from.
func (d *Decoder) lost(err error) error {
	d.gone = fmt.Errorf("%w: %w", ErrGone, err)
	d.conn.Stop(true)
	return d.gone
}
