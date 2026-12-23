// Command server is a toy DTP server, serving Dialogue (.dlg) documents for a
// small theatre booking flow.
//
// DTP in short: one request per TCP connection.
//
//	request  = verb SP absolute-url LF *(field-line LF) LF
//	field    = "field" SP quoted SP quoted
//	response = "DTP/1" SP status SP length [SP url] LF body
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxLine    = 4096
	maxRequest = 64 << 10
)

// ---------------------------------------------------------------------------
// Dialogue documents

type Option struct {
	Label  string
	Verb   string // "ask" or "tell"
	URL    string
	Fields []string
}

type Doc struct {
	Title   string
	Says    []string
	Options []Option
}

// quote writes s as a Dialogue quoted string; only \" and \\ are escapes.
func quote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func (d Doc) String() string {
	var b strings.Builder
	b.WriteString("dlg/1\n")
	b.WriteString("title " + quote(d.Title) + "\n")
	for _, s := range d.Says {
		b.WriteString("say " + quote(s) + "\n")
	}
	for _, o := range d.Options {
		b.WriteString("\noption " + quote(o.Label) + "\n")
		b.WriteString("    " + o.Verb + " " + quote(o.URL) + "\n")
		for _, f := range o.Fields {
			b.WriteString("    field " + quote(f) + "\n")
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// DTP requests and responses

type Request struct {
	Verb   string // "ASK" or "TELL"
	URL    *url.URL
	Fields map[string]string
}

type Response struct {
	Status string // OK, SEE, INVALID, NOT-FOUND, ERROR
	Doc    *Doc
	SeeURL string // only for SEE
}

func respond(status string, title string, says ...string) Response {
	return Response{Status: status, Doc: &Doc{Title: title, Says: says}}
}

func writeResponse(w io.Writer, resp Response) error {
	if resp.Status == "SEE" {
		_, err := fmt.Fprintf(w, "DTP/1 SEE 0 %s\n", resp.SeeURL)
		return err
	}
	body := resp.Doc.String()
	_, err := fmt.Fprintf(w, "DTP/1 %s %d\n%s", resp.Status, len(body), body)
	return err
}

// parseQuoted reads one quoted string from the start of s and returns its
// value and whatever follows the closing quote.
func parseQuoted(s string) (string, string, error) {
	if !strings.HasPrefix(s, `"`) {
		return "", "", errors.New("expected a quoted string")
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch c := s[i]; c {
		case '"':
			return b.String(), s[i+1:], nil
		case '\\':
			if i+1 == len(s) || (s[i+1] != '"' && s[i+1] != '\\') {
				return "", "", errors.New(`only \" and \\ are valid escapes`)
			}
			i++
			b.WriteByte(s[i])
		default:
			b.WriteByte(c)
		}
	}
	return "", "", errors.New("unterminated quoted string")
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", errors.New("request ended before a blank line")
	}
	line = strings.TrimSuffix(line, "\n")
	if len(line) > maxLine {
		return "", errors.New("line too long")
	}
	if !utf8.ValidString(line) {
		return "", errors.New("request is not valid UTF-8")
	}
	return line, nil
}

func readRequest(r io.Reader) (*Request, error) {
	br := bufio.NewReader(io.LimitReader(r, maxRequest))

	line, err := readLine(br)
	if err != nil {
		return nil, err
	}
	verb, rawURL, ok := strings.Cut(line, " ")
	if !ok || (verb != "ASK" && verb != "TELL") {
		return nil, errors.New("request line must be ASK or TELL followed by a URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "dlg" || u.Host == "" {
		return nil, errors.New("request URL must be an absolute dlg:// URL")
	}
	if u.Path == "" {
		u.Path = "/"
	}

	req := &Request{Verb: verb, URL: u, Fields: map[string]string{}}
	for {
		line, err := readLine(br)
		if err != nil {
			return nil, err
		}
		if line == "" {
			return req, nil
		}
		rest, ok := strings.CutPrefix(line, "field ")
		if !ok {
			return nil, errors.New("expected a field line or a blank line")
		}
		name, rest, err := parseQuoted(rest)
		if err != nil {
			return nil, err
		}
		rest, ok = strings.CutPrefix(rest, " ")
		if !ok {
			return nil, errors.New("field needs a name and a value")
		}
		value, rest, err := parseQuoted(rest)
		if err != nil {
			return nil, err
		}
		if rest != "" {
			return nil, errors.New("unexpected text after field value")
		}
		if _, dup := req.Fields[name]; dup {
			return nil, fmt.Errorf("field %q sent twice", name)
		}
		req.Fields[name] = value
	}
}

// ---------------------------------------------------------------------------
// Routing

type Handler func(req *Request, params map[string]string) Response

type route struct {
	verb    string
	pattern []string // path segments; "{name}" captures one segment
	fields  []string // exactly the fields this route accepts
	handle  Handler
}

type Router struct{ routes []route }

func (rt *Router) Handle(verb, pattern string, fields []string, h Handler) {
	rt.routes = append(rt.routes, route{verb, strings.Split(pattern, "/"), fields, h})
}

func match(pattern []string, path string) (map[string]string, bool) {
	segs := strings.Split(path, "/")
	if len(segs) != len(pattern) {
		return nil, false
	}
	params := map[string]string{}
	for i, p := range pattern {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			params[p[1:len(p)-1]] = segs[i]
		} else if p != segs[i] {
			return nil, false
		}
	}
	return params, true
}

func (rt *Router) Serve(req *Request) Response {
	pathFound := false
	for _, r := range rt.routes {
		params, ok := match(r.pattern, req.URL.Path)
		if !ok {
			continue
		}
		pathFound = true
		if r.verb != req.Verb {
			continue
		}
		if err := checkFields(r.fields, req.Fields); err != nil {
			return respond("INVALID", "Invalid request", err.Error())
		}
		return r.handle(req, params)
	}
	if pathFound {
		return respond("INVALID", "Invalid request", req.Verb+" is not allowed here.")
	}
	return respond("NOT-FOUND", "Not found", "There is nothing at "+req.URL.Path+".")
}

// checkFields makes sure the request carries exactly the declared fields.
func checkFields(want []string, got map[string]string) error {
	for _, f := range want {
		if _, ok := got[f]; !ok {
			return fmt.Errorf("Missing field %q.", f)
		}
	}
	if len(got) != len(want) {
		return errors.New("Request has unknown fields.")
	}
	return nil
}

// ---------------------------------------------------------------------------
// The Riverside Theatre

type offer struct {
	performance string
	tickets     int
	booking     string // set once booked
}

type booking struct {
	offer *offer
	name  string
	email string
}

type Theatre struct {
	mu          sync.Mutex
	nextOffer   int
	nextBooking int
	offers      map[string]*offer
	bookings    map[string]*booking
}

const ticketPrice = 20

var performances = map[string]string{
	"friday":   "Friday at 19:30",
	"saturday": "Saturday at 14:00",
}

func NewTheatre() *Theatre {
	return &Theatre{
		nextOffer:   7,    // so the first offer is q7, as in the post
		nextBooking: 2048, // and the first booking RT-2048
		offers:      map[string]*offer{},
		bookings:    map[string]*booking{},
	}
}

func (t *Theatre) Routes() *Router {
	rt := &Router{}
	rt.Handle("ASK", "/", nil, t.landing)
	rt.Handle("ASK", "/tickets", nil, t.landing)
	rt.Handle("ASK", "/performances/{day}/quote", []string{"Number of tickets"}, t.quote)
	rt.Handle("ASK", "/offers/{id}", nil, t.showOffer)
	rt.Handle("TELL", "/offers/{id}/book", []string{"Name", "Email address"}, t.book)
	rt.Handle("ASK", "/bookings/{ref}", nil, t.showBooking)
	return rt
}

func backToTickets() Option {
	return Option{Label: "Choose another performance or quantity", Verb: "ask", URL: "/tickets"}
}

func (t *Theatre) landing(*Request, map[string]string) Response {
	return Response{Status: "OK", Doc: &Doc{
		Title: "Riverside Theatre",
		Says: []string{
			"Book tickets for Misery.",
			fmt.Sprintf("General admission: $%d per ticket.", ticketPrice),
		},
		Options: []Option{
			{Label: performances["friday"], Verb: "ask", URL: "/performances/friday/quote", Fields: []string{"Number of tickets"}},
			{Label: performances["saturday"], Verb: "ask", URL: "/performances/saturday/quote", Fields: []string{"Number of tickets"}},
		},
	}}
}

func (t *Theatre) quote(req *Request, p map[string]string) Response {
	perf, ok := performances[p["day"]]
	if !ok {
		return respond("NOT-FOUND", "Not found", "There is no such performance.")
	}
	n, err := strconv.Atoi(req.Fields["Number of tickets"])
	if err != nil || n < 1 || n > 10 {
		resp := respond("INVALID", "Invalid number of tickets", "Please enter a whole number between 1 and 10.")
		resp.Doc.Options = []Option{backToTickets()}
		return resp
	}

	t.mu.Lock()
	id := fmt.Sprintf("q%d", t.nextOffer)
	t.nextOffer++
	t.offers[id] = &offer{performance: perf, tickets: n}
	t.mu.Unlock()

	return t.showOffer(req, map[string]string{"id": id})
}

func (t *Theatre) showOffer(_ *Request, p map[string]string) Response {
	t.mu.Lock()
	o, ok := t.offers[p["id"]]
	t.mu.Unlock()
	if !ok {
		return respond("NOT-FOUND", "Not found", "This offer does not exist.")
	}
	return Response{Status: "OK", Doc: &Doc{
		Title: "Review your booking",
		Says: []string{
			"Misery: " + o.performance + ".",
			fmt.Sprintf("%d general-admission tickets.", o.tickets),
			fmt.Sprintf("Total: $%d, payable at the venue.", o.tickets*ticketPrice),
			"Your tickets are not reserved until you confirm.",
		},
		Options: []Option{
			{Label: "Confirm booking", Verb: "tell", URL: "/offers/" + p["id"] + "/book", Fields: []string{"Name", "Email address"}},
			backToTickets(),
		},
	}}
}

func (t *Theatre) book(req *Request, p map[string]string) Response {
	name, email := req.Fields["Name"], req.Fields["Email address"]
	if name == "" || email == "" {
		resp := respond("INVALID", "Missing details", "Please provide both a name and an email address.")
		resp.Doc.Options = []Option{{Label: "Try again", Verb: "ask", URL: "/offers/" + p["id"]}}
		return resp
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	o, ok := t.offers[p["id"]]
	if !ok {
		return respond("NOT-FOUND", "Not found", "This offer does not exist.")
	}
	// Booking an offer twice is harmless: send the client to the existing booking.
	if o.booking == "" {
		o.booking = fmt.Sprintf("RT-%d", t.nextBooking)
		t.nextBooking++
		t.bookings[o.booking] = &booking{offer: o, name: name, email: email}
	}
	see := req.URL.ResolveReference(&url.URL{Path: "/bookings/" + o.booking})
	return Response{Status: "SEE", SeeURL: see.String()}
}

func (t *Theatre) showBooking(_ *Request, p map[string]string) Response {
	t.mu.Lock()
	b, ok := t.bookings[p["ref"]]
	t.mu.Unlock()
	if !ok {
		return respond("NOT-FOUND", "Not found", "There is no booking with this reference.")
	}
	return Response{Status: "OK", Doc: &Doc{
		Title: "Booking confirmed",
		Says: []string{
			"Thank you, " + b.name + ". Your booking reference is " + p["ref"] + ".",
			"Misery: " + b.offer.performance + ".",
			fmt.Sprintf("%d general-admission tickets.", b.offer.tickets),
			"Please collect your tickets at the box office.",
			fmt.Sprintf("You will pay $%d when you arrive.", b.offer.tickets*ticketPrice),
			"More information will be sent to your e-mail address at " + b.email,
		},
		Options: []Option{{Label: "Book more tickets", Verb: "ask", URL: "/tickets"}},
	}}
}

// ---------------------------------------------------------------------------
// Server

// timeout bounds how long a client may take to send its request, and how long
// we spend writing the response.
var timeout = 10 * time.Second

func handleConn(conn net.Conn, rt *Router) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(timeout))

	var resp Response
	req, err := readRequest(conn)
	if err != nil {
		resp = respond("INVALID", "Invalid request", err.Error())
	} else {
		resp = serveSafely(rt, req)
	}

	path := "-"
	if req != nil {
		path = req.Verb + " " + req.URL.Path
	}
	log.Printf("%s %s -> %s", conn.RemoteAddr(), path, resp.Status)

	conn.SetWriteDeadline(time.Now().Add(timeout))
	if err := writeResponse(conn, resp); err != nil {
		log.Printf("write: %v", err)
	}
}

// serveSafely turns a panicking handler into an ERROR response.
func serveSafely(rt *Router, req *Request) (resp Response) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic: %v", r)
			resp = respond("ERROR", "Something went wrong", "Please try again later.")
		}
	}()
	return rt.Serve(req)
}

func main() {
	addr := flag.String("addr", ":7777", "address to listen on")
	flag.Parse()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("DTP server listening on %s", *addr)

	rt := NewTheatre().Routes()
	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Printf("accept: %v", err)
			continue
		}
		go handleConn(conn, rt)
	}
}
