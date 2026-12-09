package main

import (
	"log"
	"os"

	"netease-music-mygo/internal/app"
	"netease-music-mygo/internal/player/faadproc"
)

func main() {
	// A FAAD2 decoder runs in a helper copy of this binary; see internal/player/faadproc.
	if faadproc.Helper() {
		if err := faadproc.Serve(os.Stdin, os.Stdout); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
