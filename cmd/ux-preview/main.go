//go:build cryonmobile

// ux-preview runs the real mobile HTTP host on a desktop with an isolated data
// directory. It is used for browser checks without touching a user's library.
package main

import (
	"Cryon2/internal/core"
	"Cryon2/internal/logging"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
)

func main() {
	assets := flag.String("assets", "frontend/dist", "built frontend directory")
	data := flag.String("data", "", "isolated application data directory (required)")
	urlFile := flag.String("url-file", "", "write loopback URL to this file")
	flag.Parse()
	if *data == "" {
		fmt.Fprintln(os.Stderr, "-data is required")
		os.Exit(2)
	}
	logging.SetDataDirOverride(*data)
	app := core.NewApp()
	url, stop, err := app.StartMobileServer(os.DirFS(*assets))
	if err != nil {
		panic(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	defer stop()
	app.Startup(ctx)
	defer app.Shutdown(context.Background())
	if *urlFile != "" {
		if err := os.WriteFile(*urlFile, []byte(url), 0600); err != nil {
			panic(err)
		}
	}
	fmt.Println(url)
	<-ctx.Done()
}
