// Command client is a toy terminal client for Dialogue documents served over
// DTP. It knows nothing about any particular site: everything it shows and
// every request it makes comes from the documents it receives.
//
// Usage:
//
//	client [-connect host:port] dlg://riverside.theater/tickets
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"dialogue/dtp"
)

type UI struct {
	in   *bufio.Scanner
	out  io.Writer
	dial dtp.Dialer
}

func (ui *UI) prompt(label string) (string, bool) {
	fmt.Fprint(ui.out, label)
	if !ui.in.Scan() {
		return "", false
	}
	return ui.in.Text(), true
}

func (ui *UI) show(status string, doc *dtp.Doc) {
	fmt.Fprintln(ui.out)
	if status != "OK" {
		fmt.Fprintf(ui.out, "[%s] ", status)
	}
	fmt.Fprintf(ui.out, "== %s ==\n", doc.Title)
	for _, s := range doc.Says {
		fmt.Fprintln(ui.out, s)
	}
	if len(doc.Options) > 0 {
		fmt.Fprintln(ui.out)
	}
	for i, o := range doc.Options {
		fmt.Fprintf(ui.out, "  %d) %s\n", i+1, o.Label)
	}
}

// choose asks the user to pick an option; it returns false if they quit.
func (ui *UI) choose(doc *dtp.Doc) (dtp.Option, bool) {
	for {
		answer, ok := ui.prompt("> ")
		if !ok || answer == "q" {
			return dtp.Option{}, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(answer))
		if err == nil && n >= 1 && n <= len(doc.Options) {
			return doc.Options[n-1], true
		}
		fmt.Fprintf(ui.out, "Pick a number from 1 to %d, or q to quit.\n", len(doc.Options))
	}
}

func (ui *UI) Run(start *url.URL) error {
	resp, base, err := dtp.Follow(ui.dial, "ASK", start, nil)
	if err != nil {
		return err
	}
	for {
		ui.show(resp.Status, resp.Doc)
		if len(resp.Doc.Options) == 0 {
			return nil // a terminal document: the conversation is over
		}

		opt, ok := ui.choose(resp.Doc)
		if !ok {
			return nil
		}
		var fields []dtp.Field
		for _, name := range opt.Fields {
			value, ok := ui.prompt(name + ": ")
			if !ok {
				return nil
			}
			fields = append(fields, dtp.Field{Name: name, Value: value})
		}
		target, err := dtp.Resolve(base, opt.URL) // relative to the current document
		if err != nil {
			fmt.Fprintf(ui.out, "This option has a bad URL: %q\n", opt.URL)
			continue
		}

		next, nextBase, err := dtp.Follow(ui.dial, strings.ToUpper(opt.Verb), target, fields)
		if err != nil {
			fmt.Fprintf(ui.out, "\nRequest failed: %v\n", err)
			if opt.Verb == "tell" {
				// Never retry a TELL behind the user's back: it may have gone through.
				fmt.Fprintln(ui.out, "It may or may not have been carried out. It was not retried.")
			}
			continue // show the current document again
		}
		resp, base = next, nextBase
	}
}

func main() {
	connect := flag.String("connect", "", "host:port to connect to, instead of the URL's host")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: client [-connect host:port] dlg://host/path")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	start, err := dtp.ParseStart(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	ui := &UI{in: bufio.NewScanner(os.Stdin), out: os.Stdout, dial: dtp.TCPDialer(*connect)}
	if err := ui.Run(start); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
