package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
)

func run(dir string, parent io.Reader, reply io.Writer) error {
	r, err := runtime.Start(dir)
	if err != nil {
		return err
	}
	defer r.Stop()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err = json.NewEncoder(reply).Encode(r.Info); err != nil {
		return err
	}
	end := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, parent); close(end) }()
	select {
	case <-signals:
	case <-end:
	case <-r.Done:
		return errors.New("local listener stopped")
	}
	return r.Stop()
}

func main() {
	dir := flag.String("data", "", "absolute profile directory")
	flag.Parse()
	if err := run(*dir, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "drive-sidecar: startup or shutdown failed")
		os.Exit(1)
	}
}
