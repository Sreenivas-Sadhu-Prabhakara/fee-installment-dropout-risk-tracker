// Command fee-installment-dropout-risk-tracker keeps a coaching centre's
// installment fee plans as an append-only ledger, derives what each student
// owes by replaying it, and shows — signal by signal, with the numbers — which
// students the centre might want to go and talk to.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: there is no telemetry, no update check, and no SMS or
// WhatsApp gateway. Reminders are PREPARED here and sent by a human from their
// own phone.
//
// The data file holds students' names, phone numbers, attendance and test
// scores, and in a coaching centre that is frequently personal data about
// children. It never leaves this machine. See the README for who can read it.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./fee-installment-dropout-risk-tracker-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("fee-installment-dropout-risk-tracker: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	// Nothing about a student is ever logged — no name, no id, no request
	// path. The startup lines below are the only thing this tool prints.
	out := log.New(os.Stdout, "", 0)
	out.Printf("Fee instalment and retention tracker")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere, and no message is ever sent by this tool")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
