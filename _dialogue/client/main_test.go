package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const landingDoc = `dlg/1
title "Riverside Theatre"
say "Book tickets for Misery."
say "General admission: $20 per ticket."

option "Friday at 19:30"
    ask "/performances/friday/quote"
    field "Number of tickets"

option "Saturday at 14:00"
    ask "/performances/saturday/quote"
    field "Number of tickets"
`

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// ---------------------------------------------------------------------------
// Fake server: hands each request to a function and writes back its answer.

type fakeServer struct {
	mu       sync.Mutex
	requests []string
	hosts    []string
	handle   func(req string) string
}

func (s *fakeServer) dial(host string) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		br := bufio.NewReader(server)
		var req strings.Builder
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			req.WriteString(line)
			if line == "\n" {
				break
			}
		}
		s.mu.Lock()
		s.requests = append(s.requests, req.String())
		s.hosts = append(s.hosts, host)
		s.mu.Unlock()
		io.WriteString(server, s.handle(req.String()))
	}()
	return client, nil
}

func ok(doc string) string { return fmt.Sprintf("DTP/1 OK %d\n%s", len(doc), doc) }

// ---------------------------------------------------------------------------
// The terminal UI

// theatre is a tiny stand-in for the real server, enough to walk the post's flow.
func theatre(req string) string {
	line, _, _ := strings.Cut(req, "\n")
	switch {
	case line == "ASK dlg://riverside.theater/tickets":
		return ok(landingDoc)
	case line == "ASK dlg://riverside.theater/performances/friday/quote":
		if !strings.Contains(req, `field "Number of tickets" "2"`) {
			return ok("dlg/1\ntitle \"Invalid number of tickets\"\noption \"Back\"\n    ask \"/tickets\"\n")
		}
		return ok("dlg/1\ntitle \"Review your booking\"\nsay \"2 tickets.\"\n\n" +
			"option \"Confirm booking\"\n    tell \"/offers/q7/book\"\n    field \"Name\"\n    field \"Email address\"\n")
	case line == "TELL dlg://riverside.theater/offers/q7/book":
		return "DTP/1 SEE 0 dlg://riverside.theater/bookings/RT-2048\n"
	case line == "ASK dlg://riverside.theater/bookings/RT-2048":
		return ok("dlg/1\ntitle \"Booking confirmed\"\nsay \"Thank you, Sam.\"\n")
	}
	doc := "dlg/1\ntitle \"Not found\"\n"
	return fmt.Sprintf("DTP/1 NOT-FOUND %d\n%s", len(doc), doc)
}

func runUI(t *testing.T, srv *fakeServer, start, input string) (string, error) {
	t.Helper()
	var out strings.Builder
	ui := &UI{in: bufio.NewScanner(strings.NewReader(input)), out: &out, dial: srv.dial}
	err := ui.Run(mustURL(t, start))
	return out.String(), err
}

func TestUIWalkthrough(t *testing.T) {
	srv := &fakeServer{handle: theatre}
	input := "1\n2\n1\nSam\nthespianSamantha@gmail.com\n"
	out, err := runUI(t, srv, "dlg://riverside.theater/tickets", input)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"== Riverside Theatre ==", "  1) Friday at 19:30", "  2) Saturday at 14:00",
		"Number of tickets: ", "== Review your booking ==", "Name: ", "Email address: ",
		"== Booking confirmed ==", "Thank you, Sam.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	wantReqs := []string{
		"ASK dlg://riverside.theater/tickets\n\n",
		"ASK dlg://riverside.theater/performances/friday/quote\nfield \"Number of tickets\" \"2\"\n\n",
		"TELL dlg://riverside.theater/offers/q7/book\nfield \"Name\" \"Sam\"\nfield \"Email address\" \"thespianSamantha@gmail.com\"\n\n",
		"ASK dlg://riverside.theater/bookings/RT-2048\n\n",
	}
	if !reflect.DeepEqual(srv.requests, wantReqs) {
		t.Errorf("requests:\n%q\nwant:\n%q", srv.requests, wantReqs)
	}
}

func TestUIRejectsBadChoices(t *testing.T) {
	srv := &fakeServer{handle: theatre}
	out, err := runUI(t, srv, "dlg://riverside.theater/tickets", "0\n3\nabc\n\nq\n")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "Pick a number from 1 to 2"); n != 4 {
		t.Errorf("got %d complaints, want 4:\n%s", n, out)
	}
	if len(srv.requests) != 1 {
		t.Errorf("bad choices caused requests: %q", srv.requests)
	}
}

func TestUIShowsNonOKStatus(t *testing.T) {
	srv := &fakeServer{handle: theatre}
	out, _ := runUI(t, srv, "dlg://riverside.theater/nope", "")
	if !strings.Contains(out, "[NOT-FOUND] == Not found ==") {
		t.Errorf("got:\n%s", out)
	}
}

func TestUIEndOfInputQuits(t *testing.T) {
	srv := &fakeServer{handle: theatre}
	if _, err := runUI(t, srv, "dlg://riverside.theater/tickets", "1\n"); err != nil {
		t.Errorf("EOF while filling in a field should just quit: %v", err)
	}
	if len(srv.requests) != 1 {
		t.Errorf("a half-filled option was sent: %q", srv.requests)
	}
}

func TestUIStartFailure(t *testing.T) {
	srv := &fakeServer{handle: func(string) string { return "garbage\n" }}
	if _, err := runUI(t, srv, "dlg://h/", ""); err == nil {
		t.Error("expected an error for a broken start page")
	}
}

func TestUITellIsNeverRetried(t *testing.T) {
	tells := 0
	srv := &fakeServer{}
	srv.handle = func(req string) string {
		if strings.HasPrefix(req, "TELL ") {
			tells++
			return "garbage\n" // the TELL may have happened; the response is broken
		}
		return ok("dlg/1\ntitle \"T\"\noption \"Do it\"\n    tell \"/do\"\n")
	}
	out, err := runUI(t, srv, "dlg://h/", "1\nq\n")
	if err != nil {
		t.Fatal(err)
	}
	if tells != 1 {
		t.Errorf("TELL sent %d times", tells)
	}
	if !strings.Contains(out, "It was not retried.") {
		t.Errorf("user was not told:\n%s", out)
	}
	if strings.Count(out, "== T ==") != 2 {
		t.Errorf("the current document should be shown again:\n%s", out)
	}
}

func TestUIRelativeURLsResolveAgainstCurrentDoc(t *testing.T) {
	srv := &fakeServer{handle: func(req string) string {
		line, _, _ := strings.Cut(req, "\n")
		switch line {
		case "ASK dlg://h/a/b":
			return ok("dlg/1\ntitle \"B\"\noption \"Next\"\n    ask \"c\"\noption \"Root\"\n    ask \"/d\"\n")
		case "ASK dlg://h/a/c":
			return ok("dlg/1\ntitle \"C\"\noption \"Root\"\n    ask \"/d\"\n")
		case "ASK dlg://h/d":
			return ok("dlg/1\ntitle \"D\"\n")
		}
		return "garbage\n"
	}}
	if _, err := runUI(t, srv, "dlg://h/a/b", "1\n1\n"); err != nil {
		t.Fatal(err)
	}
	want := []string{"ASK dlg://h/a/b\n\n", "ASK dlg://h/a/c\n\n", "ASK dlg://h/d\n\n"}
	if !reflect.DeepEqual(srv.requests, want) {
		t.Errorf("got %q", srv.requests)
	}
}

func TestUIRejectsNonDlgOptionURL(t *testing.T) {
	srv := &fakeServer{handle: func(string) string {
		return ok("dlg/1\ntitle \"T\"\noption \"Away\"\n    ask \"http://example.com/\"\n")
	}}
	out, err := runUI(t, srv, "dlg://h/", "1\nq\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "bad URL") || len(srv.requests) != 1 {
		t.Errorf("got %q requests, output:\n%s", srv.requests, out)
	}
}
