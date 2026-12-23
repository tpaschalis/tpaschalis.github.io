package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	log.SetOutput(io.Discard) // keep the server's request log out of test output
	os.Exit(m.Run())
}

// The three documents from the post, byte for byte. If these change, the
// lengths in the post's walkthrough (294, 359, 384) need updating too.
const (
	landingDoc = `dlg/1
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
	reviewDoc = `dlg/1
title "Review your booking"
say "Misery: Friday at 19:30."
say "2 general-admission tickets."
say "Total: $40, payable at the venue."
say "Your tickets are not reserved until you confirm."

option "Confirm booking"
    tell "/offers/q7/book"
    field "Name"
    field "Email address"

option "Choose another performance or quantity"
    ask "/tickets"
`
	confirmationDoc = `dlg/1
title "Booking confirmed"
say "Thank you, Sam. Your booking reference is RT-2048."
say "Misery: Friday at 19:30."
say "2 general-admission tickets."
say "Please collect your tickets at the box office."
say "You will pay $40 when you arrive."
say "More information will be sent to your e-mail address at thespianSamantha@gmail.com"

option "Book more tickets"
    ask "/tickets"
`
)

// roundTrip sends raw bytes to a server connection and returns everything the
// server writes back before closing.
func roundTrip(t *testing.T, rt *Router, raw string) string {
	t.Helper()
	client, server := net.Pipe()
	done := make(chan struct{})
	go func() {
		handleConn(server, rt)
		close(done)
	}()
	go func() {
		io.WriteString(client, raw)
	}()
	out, err := io.ReadAll(client)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	<-done
	return string(out)
}

func statusLine(resp string) string {
	line, _, _ := strings.Cut(resp, "\n")
	return line
}

// ---------------------------------------------------------------------------
// Quoted strings

func TestQuoteRoundTrip(t *testing.T) {
	for _, s := range []string{
		"", "plain", `say "hi"`, `back\slash`, `\"`, `\\"\\`, "unicode: καλημέρα ☕", "  spaces  ",
	} {
		q := quote(s)
		got, rest, err := parseQuoted(q)
		if err != nil || got != s || rest != "" {
			t.Errorf("quote(%q) = %s; parse gave %q, rest %q, err %v", s, q, got, rest, err)
		}
	}
}

func TestQuoteEscapes(t *testing.T) {
	if got, want := quote(`a"b\c`), `"a\"b\\c"`; got != want {
		t.Errorf("quote = %s, want %s", got, want)
	}
}

func TestParseQuoted(t *testing.T) {
	tests := []struct {
		in, value, rest string
		wantErr         bool
	}{
		{in: `"abc" tail`, value: "abc", rest: " tail"},
		{in: `""`, value: ""},
		{in: `"a\"b"`, value: `a"b`},
		{in: `"a\\b"`, value: `a\b`},
		{in: `"a\\"`, value: `a\`},
		{in: `abc`, wantErr: true},
		{in: ``, wantErr: true},
		{in: `"abc`, wantErr: true},
		{in: `"a\"`, wantErr: true},
		{in: `"a\q"`, wantErr: true},
		{in: `"a\n"`, wantErr: true},
		{in: `"a\`, wantErr: true},
	}
	for _, tt := range tests {
		value, rest, err := parseQuoted(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseQuoted(%q): expected error, got %q", tt.in, value)
			}
			continue
		}
		if err != nil || value != tt.value || rest != tt.rest {
			t.Errorf("parseQuoted(%q) = %q, %q, %v; want %q, %q", tt.in, value, rest, err, tt.value, tt.rest)
		}
	}
}

// ---------------------------------------------------------------------------
// Documents

func TestDocString(t *testing.T) {
	d := Doc{
		Title: "T",
		Says:  []string{`He said "hi"`},
		Options: []Option{
			{Label: "A", Verb: "ask", URL: "/a"},
			{Label: "B", Verb: "tell", URL: "/b", Fields: []string{"x", "y"}},
		},
	}
	want := `dlg/1
title "T"
say "He said \"hi\""

option "A"
    ask "/a"

option "B"
    tell "/b"
    field "x"
    field "y"
`
	if got := d.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTerminalDoc(t *testing.T) {
	d := Doc{Title: "End", Says: []string{"Bye."}}
	if got, want := d.String(), "dlg/1\ntitle \"End\"\nsay \"Bye.\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Requests

func TestReadRequestValid(t *testing.T) {
	req, err := readRequest(strings.NewReader(
		"TELL dlg://riverside.theater/offers/q7/book\n" +
			`field "Name" "Sam \"The Thespian\""` + "\n" +
			`field "Email address" ""` + "\n" +
			"\n" +
			"ignored trailing bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if req.Verb != "TELL" || req.URL.Host != "riverside.theater" || req.URL.Path != "/offers/q7/book" {
		t.Errorf("unexpected request line: %s %s", req.Verb, req.URL)
	}
	if got := req.Fields["Name"]; got != `Sam "The Thespian"` {
		t.Errorf("Name = %q", got)
	}
	if got, ok := req.Fields["Email address"]; !ok || got != "" {
		t.Errorf("Email address = %q, %v; want empty and present", got, ok)
	}
	if len(req.Fields) != 2 {
		t.Errorf("got %d fields, want 2", len(req.Fields))
	}
}

func TestReadRequestEmptyPathIsRoot(t *testing.T) {
	req, err := readRequest(strings.NewReader("ASK dlg://riverside.theater\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Path != "/" {
		t.Errorf("path = %q, want /", req.URL.Path)
	}
}

func TestReadRequestInvalid(t *testing.T) {
	tests := map[string]string{
		"empty":                "",
		"no blank line":        "ASK dlg://h/\n",
		"no newline at all":    "ASK dlg://h/",
		"lowercase verb":       "ask dlg://h/\n\n",
		"unknown verb":         "GET dlg://h/\n\n",
		"no URL":               "ASK\n\n",
		"relative URL":         "ASK /tickets\n\n",
		"wrong scheme":         "ASK http://h/\n\n",
		"missing host":         "ASK dlg:///tickets\n\n",
		"CRLF line endings":    "ASK dlg://h/\r\n\r\n",
		"not a field line":     "ASK dlg://h/\nsay \"hi\"\n\n",
		"field without value":  "ASK dlg://h/\nfield \"a\"\n\n",
		"field unquoted":       "ASK dlg://h/\nfield a b\n\n",
		"two spaces":           "ASK dlg://h/\nfield \"a\"  \"b\"\n\n",
		"trailing text":        "ASK dlg://h/\nfield \"a\" \"b\" x\n\n",
		"bad escape":           "ASK dlg://h/\nfield \"a\" \"\\q\"\n\n",
		"duplicate field":      "ASK dlg://h/\nfield \"a\" \"1\"\nfield \"a\" \"2\"\n\n",
		"invalid UTF-8":        "ASK dlg://h/\nfield \"a\" \"\xff\"\n\n",
		"indented field":       "ASK dlg://h/\n  field \"a\" \"b\"\n\n",
		"line over 4096 bytes": "ASK dlg://h/\nfield \"a\" \"" + strings.Repeat("x", maxLine) + "\"\n\n",
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if req, err := readRequest(strings.NewReader(raw)); err == nil {
				t.Errorf("expected error, got %+v", req)
			}
		})
	}
}

func TestReadRequestLineLimitBoundary(t *testing.T) {
	// A field line of exactly maxLine bytes is allowed.
	prefix := `field "a" "`
	value := strings.Repeat("x", maxLine-len(prefix)-1)
	line := prefix + value + `"`
	if len(line) != maxLine {
		t.Fatalf("test setup: line is %d bytes", len(line))
	}
	if _, err := readRequest(strings.NewReader("ASK dlg://h/\n" + line + "\n\n")); err != nil {
		t.Errorf("line of exactly %d bytes rejected: %v", maxLine, err)
	}
}

func TestReadRequestSizeLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("ASK dlg://h/\n")
	for i := 0; b.Len() < maxRequest; i++ {
		fmt.Fprintf(&b, "field \"f%d\" \"%s\"\n", i, strings.Repeat("x", 1000))
	}
	b.WriteString("\n")
	if _, err := readRequest(strings.NewReader(b.String())); err == nil {
		t.Error("expected oversized request to be rejected")
	}
}

// ---------------------------------------------------------------------------
// Responses

func TestWriteResponse(t *testing.T) {
	var b strings.Builder
	doc := &Doc{Title: "Hi"}
	if err := writeResponse(&b, Response{Status: "OK", Doc: doc}); err != nil {
		t.Fatal(err)
	}
	body := doc.String()
	if want := fmt.Sprintf("DTP/1 OK %d\n%s", len(body), body); b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}

	b.Reset()
	writeResponse(&b, Response{Status: "SEE", SeeURL: "dlg://h/x"})
	if want := "DTP/1 SEE 0 dlg://h/x\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestLengthCountsBytes(t *testing.T) {
	var b strings.Builder
	doc := &Doc{Title: "Καλημέρα"} // multi-byte characters
	writeResponse(&b, Response{Status: "OK", Doc: doc})
	if want := fmt.Sprintf("DTP/1 OK %d", len(doc.String())); statusLine(b.String()) != want {
		t.Errorf("status line %q, want %q", statusLine(b.String()), want)
	}
}

// ---------------------------------------------------------------------------
// Routing

func TestMatch(t *testing.T) {
	pattern := strings.Split("/offers/{id}/book", "/")
	if p, ok := match(pattern, "/offers/q7/book"); !ok || p["id"] != "q7" {
		t.Errorf("match = %v, %v", p, ok)
	}
	for _, path := range []string{"/offers/q7", "/offers/q7/book/x", "/offer/q7/book", "/"} {
		if _, ok := match(pattern, path); ok {
			t.Errorf("%s should not match", path)
		}
	}
	if _, ok := match(strings.Split("/", "/"), "/"); !ok {
		t.Error("/ should match /")
	}
}

func testRouter(h Handler) *Router {
	rt := &Router{}
	rt.Handle("ASK", "/a", []string{"x", "y"}, h)
	rt.Handle("TELL", "/b", nil, h)
	return rt
}

func TestRouterStatuses(t *testing.T) {
	ok := func(*Request, map[string]string) Response { return respond("OK", "fine") }
	rt := testRouter(ok)

	tests := []struct {
		name, raw, want string
	}{
		{"all fields", "ASK dlg://h/a\nfield \"x\" \"1\"\nfield \"y\" \"\"\n\n", "OK"},
		{"fields in other order", "ASK dlg://h/a\nfield \"y\" \"1\"\nfield \"x\" \"2\"\n\n", "OK"},
		{"missing field", "ASK dlg://h/a\nfield \"x\" \"1\"\n\n", "INVALID"},
		{"unknown field", "ASK dlg://h/a\nfield \"x\" \"1\"\nfield \"y\" \"2\"\nfield \"z\" \"3\"\n\n", "INVALID"},
		{"wrong field name", "ASK dlg://h/a\nfield \"x\" \"1\"\nfield \"Y\" \"2\"\n\n", "INVALID"},
		{"fields where none expected", "TELL dlg://h/b\nfield \"x\" \"1\"\n\n", "INVALID"},
		{"wrong verb", "TELL dlg://h/a\nfield \"x\" \"1\"\nfield \"y\" \"2\"\n\n", "INVALID"},
		{"unknown path", "ASK dlg://h/nope\n\n", "NOT-FOUND"},
		{"malformed request", "HELLO\n\n", "INVALID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := roundTrip(t, rt, tt.raw)
			if got := strings.Fields(statusLine(resp)); len(got) < 2 || got[1] != tt.want {
				t.Errorf("status line %q, want %s", statusLine(resp), tt.want)
			}
		})
	}
}

func TestPanicBecomesError(t *testing.T) {
	rt := testRouter(func(*Request, map[string]string) Response { panic("boom") })
	resp := roundTrip(t, rt, "TELL dlg://h/b\n\n")
	if !strings.HasPrefix(resp, "DTP/1 ERROR ") {
		t.Errorf("got %q", statusLine(resp))
	}
}

// Every non-SEE response must be a well-framed .dlg document.
func TestResponsesAreFramed(t *testing.T) {
	rt := NewTheatre().Routes()
	for _, raw := range []string{
		"ASK dlg://riverside.theater/tickets\n\n",
		"ASK dlg://riverside.theater/nope\n\n",
		"garbage\n\n",
		"ASK dlg://riverside.theater/performances/friday/quote\nfield \"Number of tickets\" \"x\"\n\n",
	} {
		resp := roundTrip(t, rt, raw)
		head, body, _ := strings.Cut(resp, "\n")
		parts := strings.Fields(head)
		if len(parts) != 3 || parts[0] != "DTP/1" {
			t.Errorf("bad status line %q", head)
			continue
		}
		if parts[2] != fmt.Sprint(len(body)) {
			t.Errorf("%q: length %s but body is %d bytes", head, parts[2], len(body))
		}
		if !strings.HasPrefix(body, "dlg/1\ntitle ") {
			t.Errorf("%q: body is not a dlg document: %q", head, body)
		}
	}
}

// A client that sends half a request and then goes quiet still gets an
// INVALID response once the read deadline passes.
func TestSlowClientGetsInvalid(t *testing.T) {
	old := timeout
	timeout = 100 * time.Millisecond
	defer func() { timeout = old }()

	resp := roundTrip(t, NewTheatre().Routes(), "ASK dlg://riverside.theater/tickets\n")
	if !strings.HasPrefix(resp, "DTP/1 INVALID ") {
		t.Errorf("got %q", resp)
	}
}

// ---------------------------------------------------------------------------
// The theatre flow from the post

func TestPostWalkthrough(t *testing.T) {
	rt := NewTheatre().Routes()
	steps := []struct {
		raw, want string
	}{
		{
			"ASK dlg://riverside.theater/tickets\n\n",
			"DTP/1 OK 294\n" + landingDoc,
		},
		{
			"ASK dlg://riverside.theater/performances/friday/quote\nfield \"Number of tickets\" \"2\"\n\n",
			"DTP/1 OK 359\n" + reviewDoc,
		},
		{
			"TELL dlg://riverside.theater/offers/q7/book\nfield \"Name\" \"Sam\"\nfield \"Email address\" \"thespianSamantha@gmail.com\"\n\n",
			"DTP/1 SEE 0 dlg://riverside.theater/bookings/RT-2048\n",
		},
		{
			"ASK dlg://riverside.theater/bookings/RT-2048\n\n",
			"DTP/1 OK 384\n" + confirmationDoc,
		},
	}
	for i, s := range steps {
		if got := roundTrip(t, rt, s.raw); got != s.want {
			t.Fatalf("step %d:\ngot:\n%s\nwant:\n%s", i+1, got, s.want)
		}
	}
}

func TestRootIsLanding(t *testing.T) {
	rt := NewTheatre().Routes()
	if got := roundTrip(t, rt, "ASK dlg://riverside.theater/\n\n"); got != "DTP/1 OK 294\n"+landingDoc {
		t.Errorf("got %q", got)
	}
}

func quoteReq(day, tickets string) string {
	return fmt.Sprintf("ASK dlg://riverside.theater/performances/%s/quote\nfield \"Number of tickets\" %s\n\n", day, quote(tickets))
}

func bookReq(id, name, email string) string {
	return fmt.Sprintf("TELL dlg://riverside.theater/offers/%s/book\nfield \"Name\" %s\nfield \"Email address\" %s\n\n", id, quote(name), quote(email))
}

func TestQuoteValidation(t *testing.T) {
	rt := NewTheatre().Routes()
	for _, n := range []string{"", "0", "11", "-1", "banana", "2.5", " 2"} {
		resp := roundTrip(t, rt, quoteReq("friday", n))
		if !strings.HasPrefix(resp, "DTP/1 INVALID ") {
			t.Errorf("%q tickets: got %q", n, statusLine(resp))
		}
		if !strings.Contains(resp, `ask "/tickets"`) {
			t.Errorf("%q tickets: INVALID response should offer a way back", n)
		}
	}
	for _, n := range []string{"1", "10"} {
		if resp := roundTrip(t, rt, quoteReq("friday", n)); !strings.HasPrefix(resp, "DTP/1 OK ") {
			t.Errorf("%q tickets: got %q", n, statusLine(resp))
		}
	}
	if resp := roundTrip(t, rt, quoteReq("sunday", "2")); !strings.HasPrefix(resp, "DTP/1 NOT-FOUND ") {
		t.Errorf("unknown performance: got %q", statusLine(resp))
	}
}

func TestSaturdayQuote(t *testing.T) {
	rt := NewTheatre().Routes()
	resp := roundTrip(t, rt, quoteReq("saturday", "3"))
	for _, want := range []string{"Misery: Saturday at 14:00.", "3 general-admission tickets.", "Total: $60"} {
		if !strings.Contains(resp, want) {
			t.Errorf("missing %q in:\n%s", want, resp)
		}
	}
}

func TestOffersAreUnique(t *testing.T) {
	rt := NewTheatre().Routes()
	a := roundTrip(t, rt, quoteReq("friday", "2"))
	b := roundTrip(t, rt, quoteReq("friday", "2"))
	if !strings.Contains(a, `"/offers/q7/book"`) || !strings.Contains(b, `"/offers/q8/book"`) {
		t.Errorf("expected offers q7 then q8, got:\n%s\n%s", a, b)
	}
}

func TestShowOffer(t *testing.T) {
	rt := NewTheatre().Routes()
	roundTrip(t, rt, quoteReq("friday", "2"))
	if got := roundTrip(t, rt, "ASK dlg://riverside.theater/offers/q7\n\n"); got != "DTP/1 OK 359\n"+reviewDoc {
		t.Errorf("got:\n%s", got)
	}
	if got := roundTrip(t, rt, "ASK dlg://riverside.theater/offers/q99\n\n"); !strings.HasPrefix(got, "DTP/1 NOT-FOUND ") {
		t.Errorf("got %q", statusLine(got))
	}
}

func TestBookTwiceIsHarmless(t *testing.T) {
	rt := NewTheatre().Routes()
	roundTrip(t, rt, quoteReq("friday", "2"))
	first := roundTrip(t, rt, bookReq("q7", "Sam", "thespianSamantha@gmail.com"))
	second := roundTrip(t, rt, bookReq("q7", "Someone Else", "other@example.com"))
	if first != second {
		t.Errorf("second booking differs:\n%s\n%s", first, second)
	}
	// The booking keeps the first booker's details.
	conf := roundTrip(t, rt, "ASK dlg://riverside.theater/bookings/RT-2048\n\n")
	if !strings.Contains(conf, "Thank you, Sam.") {
		t.Errorf("booking was overwritten:\n%s", conf)
	}
	if got := roundTrip(t, rt, "ASK dlg://riverside.theater/bookings/RT-2049\n\n"); !strings.HasPrefix(got, "DTP/1 NOT-FOUND ") {
		t.Errorf("a second booking was created: %q", statusLine(got))
	}
}

func TestBookMissingDetails(t *testing.T) {
	rt := NewTheatre().Routes()
	roundTrip(t, rt, quoteReq("friday", "2"))
	for _, tt := range [][2]string{{"", "a@b"}, {"Sam", ""}, {"", ""}} {
		resp := roundTrip(t, rt, bookReq("q7", tt[0], tt[1]))
		if !strings.HasPrefix(resp, "DTP/1 INVALID ") || !strings.Contains(resp, `ask "/offers/q7"`) {
			t.Errorf("name=%q email=%q: got\n%s", tt[0], tt[1], resp)
		}
	}
	// The failed attempts must not have booked anything.
	if got := roundTrip(t, rt, "ASK dlg://riverside.theater/bookings/RT-2048\n\n"); !strings.HasPrefix(got, "DTP/1 NOT-FOUND ") {
		t.Errorf("got %q", statusLine(got))
	}
}

func TestBookUnknownOffer(t *testing.T) {
	rt := NewTheatre().Routes()
	if got := roundTrip(t, rt, bookReq("q99", "Sam", "a@b")); !strings.HasPrefix(got, "DTP/1 NOT-FOUND ") {
		t.Errorf("got %q", statusLine(got))
	}
}

func TestSeeUsesRequestHost(t *testing.T) {
	rt := NewTheatre().Routes()
	raw := "ASK dlg://localhost:7777/performances/friday/quote\nfield \"Number of tickets\" \"1\"\n\n"
	roundTrip(t, rt, raw)
	got := roundTrip(t, rt, strings.Replace(bookReq("q7", "Sam", "a@b"), "riverside.theater", "localhost:7777", 1))
	if want := "DTP/1 SEE 0 dlg://localhost:7777/bookings/RT-2048\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEscapedFieldValuesInDocuments(t *testing.T) {
	rt := NewTheatre().Routes()
	roundTrip(t, rt, quoteReq("friday", "1"))
	roundTrip(t, rt, bookReq("q7", `Sam "The Thespian" \o/`, "a@b"))
	conf := roundTrip(t, rt, "ASK dlg://riverside.theater/bookings/RT-2048\n\n")
	if want := `say "Thank you, Sam \"The Thespian\" \\o/. Your booking`; !strings.Contains(conf, want) {
		t.Errorf("name not escaped correctly:\n%s", conf)
	}
}

func TestConcurrentBookings(t *testing.T) {
	theatre := NewTheatre()
	rt := theatre.Routes()
	const n = 50
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := roundTrip(t, rt, quoteReq("friday", "1"))
			_, after, _ := strings.Cut(resp, `tell "/offers/`)
			id, _, _ := strings.Cut(after, "/")
			roundTrip(t, rt, bookReq(id, "Sam", "a@b"))
		}()
	}
	wg.Wait()
	if len(theatre.offers) != n || len(theatre.bookings) != n {
		t.Errorf("got %d offers and %d bookings, want %d each", len(theatre.offers), len(theatre.bookings), n)
	}
}
