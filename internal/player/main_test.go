package player

import (
	"context"
	"io"
	"os"
	"testing"

	faad2 "github.com/llehouerou/go-faad2"

	"netease-music-mygo/internal/player/faadproc"
)

// envStallHelper starts a helper that accepts the connection and never answers.
const envStallHelper = "MYGO_MUSIC_FAAD_HELPER_STALL"

// TestMain lets this binary serve as the FAAD2 helper. The tests decode
// in-process instead: a helper's pipes cannot cross a synctest bubble, and
// spawning one per stream would slow the suite. Tests that exercise the helper
// itself set the decoder factories back to the production ones.
func TestMain(m *testing.M) {
	if faadproc.Helper() {
		if os.Getenv(envStallHelper) != "" {
			io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}
		if err := faadproc.Serve(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	newADTSDecoder, newMP4Decoder = inProcessFAAD, inProcessFAAD
	os.Exit(m.Run())
}

func inProcessFAAD(ctx context.Context) (faadDecoder, error) {
	return faad2.NewDecoder(ctx)
}
