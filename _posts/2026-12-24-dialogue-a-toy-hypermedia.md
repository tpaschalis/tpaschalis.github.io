---
layout: post
title:  Dialogue, a toy hypermedia
date:   2026-12-23
author: Paschalis Ts
tags:   [code, api]
description: "Dial 1 for English"
---

Frontend development was the thing I'd never get around to doing.
After nearly a decade with Go, I had no appetite for complex build systems and
chasing around shiny frameworks.

When I learned about `htmx`, it was a breath of fresh air (plus the dankest of memes).
After using it in a couple of vibe-coded side projects I decided to read the
[Hypermedia Systems](https://hypermedia.systems/) book to get a deeper
understanding of the philosophy behind it. Carson Gross is a great teacher, and
I think [grug](https://grugbrain.dev/) should be mandatory for all CS graduates.

But one thing I missed from the book was an example of what some _other_
hypermedia might look like; this post will be a journey through that.

We'll start by defining what hypermedia is, and build a hypermedia ecosystem
from the ground up.

## What is Media?

Media is a sum of _channels_ to exchange information. For us human meatbags,
this means interacting with our senses.

| Sense    | Media                                    |
| -------- | -------------------------------------    |
| Sight    | Text, pictures, movies                   |
| Hearing  | Speech, music, podcasts                  |
| Touch    | Sculpture, haptics                       |
| Taste    | Gastronomy, cultural identity            |
| Smell    | Olfactory recognition, subconscious cues |

Writing this matrix felt weird. Why do the first two feel like _real_ examples,
but the last two don't?
I have no good answer, but my guess is that it has to do with _information
density_. You can imagine texting someone more as communication than cooking
them a meal, but they're somehow both valid.

## What is hypermedia then?

Here's how Wikipedia defines hypermedia:

> Hypermedia is a type of multimedia that features interactive elements, such
> as hypertext, buttons, or interactive images and videos, allowing users to
> navigate and engage with content in a non-linear manner

The book goes into more detail and defines the [components of a hypermedia system](https://hypermedia.systems/components-of-a-hypermedia-system/)
in the self-titled chapter. Let's revisit what the book regards as requirements
for a hypermedia system:

* A hypermedia, such as HTML.
* A network protocol, such as HTTP.
* A server that presents a hypermedia API responding to network requests with hypermedia responses.
* A client that properly interprets those responses.

## A new hypermedia

Dialogue is a new toy hypermedia. It provides a way to describe
conversations between a user and a server, like a ticket booking flow, a call
center interaction or a small text adventure game.

Each document describes a turn in a conversation, starting with the server, and
(optionally) having the user respond or act on it. The user initiates the
conversation using their hypermedia client.

We'll start with defining a spec for it. All Dialogue (.dlg) documents must
start with declaring their type and a title.

```
dlg/1
title "Acme Corp Support"
```

First off, the server needs to be able to _say_ something, give some
information to the user. Simple enough:

```
say "Good morning!"
say "How can I help you?"
```

Then, for a proper conversation, the user needs to be able to respond, right?

The document describes the _options_ the user has as to how to continue the
conversation.
If a document offers no `option` keyword to the user, it is terminal i.e. the
conversation ends there.
The argument to the `option` keyword is just a display label.

Basically, the `option` is _the hypermedia control_, what allows the
interactivity for navigating and engaging with the content as in the original
definition we saw.

```
option "hours"
   ...
option "order_cancel"
   ...
option "order_status"
   ...
```

This control allows he user to respond in two ways. First, the user needs to be
able to _ask_ something.  Conceptually, this is similar to looking up a resource.

The `field` keyword can carry extra information that the user asks about;
similar to how one might think of URL parameters
`/order/status?order_id=<order_id>`.

```
option "hours"
    ask "/hours"
```

```
option "order_status"
    ask   "/order/status"
    field "order_id"
```

Then, they also need to be able to _tell_ something to the server.
The `field` keyword still carries extra information for the user's action.
Conceptually this is acting on some resource, like a form POST.

```
option "order_cancel"
    tell  "/orders/cancel"
    field "reason"
    field "order_id"
```

Easy enough? One important part is that everything a Dialogue client can do
must be spelled out by the Dialogue document; there's no hidden or implicit
information on the client. This is about the RESTful idea that the book
describes again and again; we'll come back to this.

Let's get some more technical notes out of the way.

* All .dlg documents are UTF-8. Lines end with `LF`.
* The first line MUST be exactly `dlg/1`.
* Leading whitespace on a line is stripped. Indentation is decorative.
* Blank lines are ignored.
* A line whose first non-space character is # is a comment and is ignored.
* Maximum line length 4096 bytes; maximum document size 64 KiB. A document exceeding either is malformed.
* After the first line, each non-comment line is a keyword, followed by a space and a quoted argument.
* Every keyword requires exactly one quoted string as its argument.
* Each `option` line must be followed by exactly one `ask` or `tell` keyword and
zero or more `field`s.
* The `ask`, `tell`, and `field` keywords cannot appear outside of an `option`.
* Each `field` describes a single-line text input that must be supplied, but
  its value can be empty. There are no types, defaults or validations attached.
  Each `field` argument must be unique within the `option`, but may appear
  elsewhere in the document.
* Escaping is only supported as `\"` and `\\` .

So here's a flow of a conversation, described as Dialogue documents.

The first turn is the landing page. The user has the option to ask for a
quote on a number of tickets for a specific performance.
```
dlg/1
title "Riverside Theatre"
say "Book tickets for Misery."
say "General admission: $20 per ticket."

option "Friday at 19:30"
    ask "/performances/friday/quote"
    field "Number of tickets"

option "Saturday at 14:00"
    ask "/performances/saturday/quote"
    field "Number of tickets"
```

The second part is the ticket confirmation. The user can either confirm
their reservation or go back and choose some other option. The confirmation URL
is returned by the server, not built by the client, coming back to the idea of
'Hypermedia As The Engine of Application State' (HATEOAS).

```
dlg/1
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
```

The final turn is a system confirmation of the user's selection.

```
dlg/1
title "Booking confirmed"
say "Thank you, Sam. Your booking reference is RT-2048."
say "Misery: Friday at 19:30."
say "2 general-admission tickets."
say "Please collect your tickets at the box office."
say "You will pay $40 when you arrive."
say "More information will be sent to your e-mail address at thespianSamantha@gmail.com"

option "Book more tickets"
    ask "/tickets"
```

## A new network protocol

When discussing hypermedia, people's minds go naturally to HTTP. Well, it
_does_ stand for Hypertext Transfer Protocol, the leading hypermedia, but it
doesn't have to be the only one.

We'll build a new toy network protocol; let's call it DTP - Dialogue Transfer
Protocol.
It follows the client-server model, with one request per connection. The client
connects, sends one request, gets one response (mapping to one turn of
conversation) and the connection closes.

We'll also use URLs to refer to resources, using the `dlg://` scheme and use
port 7777 for all connections.

### Requests

Client requests in DTP support two verbs, `ASK` and `TELL` matching our
protocol's actions, much like GET/POST in HTTP.

`ASK` must be idempotent and not only used to look up resources; we need to use
`TELL` for that.

The request body has one line per field as `field "<name>" "<value>"` and
a blank line ends the request. A client must send exactly the fields that the
chosen option declares, with empty values allowed, and the server rejects
requests with unknown or missing fields.

Example requests:
```
ASK dlg://riverside.theater/performances/friday/quote
field "Number of tickets" "2"
```

```
TELL dlg://riverside.theater/offers/q7/book
field "Name" "Sam"
field "Email address" "thespianSamantha@gmail.com"
```

### Responses

Then, we move on to server responses. Responses look like this:
```
DTP/1 <status> <length> [url]
<length bytes of a .dlg document>
```

where the set of available statuses is:

| Status    | Meaning                                            |
| --------- | -------------------------------------------------- |
| OK        | Here's the next turn (i.e. HTTP 200)               |
| SEE       | Go to `[url]` (i.e. HTTP 303), uses 0 length       |
| INVALID   | The request or fields were invalid (i.e. HTTP 400) |
| NOT-FOUND | Could not locate resource (i.e. HTTP 404)          |
| ERROR     | Server-side failure (i.e. HTTP 500)                |

Here's how the request-response pairs might look:

```
→ ASK dlg://riverside.theater/tickets
← DTP/1 OK 294        (landing page)

→ ASK dlg://riverside.theater/performances/friday/quote
  field "Number of tickets" "2"
← DTP/1 OK 359        (review page, containing tell "/offers/q7/book")

→ TELL dlg://riverside.theater/offers/q7/book
  field "Name" "Sam"
  field "Email address" "thespianSamantha@gmail.com"
← DTP/1 SEE 0 dlg://riverside.theater/bookings/RT-2048

→ ASK dlg://riverside.theater/bookings/RT-2048
← DTP/1 OK 384        (confirmation)
```

Again, we'll come back to this when discussing the RESTfulness of the system,
but two things to point out here.
First, the ASK request does not create any bookings, only TELL does.
The server returns a resource, a (temporary) computed offer that the user can
choose to either confirm or ignore.
Second, after confirming the booking, the client follows the SEE with a plain
ASK and no fields; this helps with the [Post/Redirect/Get problem](https://en.wikipedia.org/wiki/Post/Redirect/Get)
and provides a helpful bookmark to the final result.

## Is this RESTful?

Let's take a look at the constraints that Fielding outlines, as listed in the book:

> It is a client-server architecture (section 5.1.2).

This is clear-cut.

> It must be stateless; (section 5.1.3) that is, every request contains all information necessary to respond to that request.

We've explored this a little throughout this post, but yes, Dialogue's
simplicity depends on this statelessness. In our original example, information
is shared via resources (like a ticket offer), not via a session cookie.

> It must allow for caching (section 5.1.4).

Dialogue _kinda_ allows for caching, just not in the same way as HTTP. There's
no sophisticated system around the controls, and caching the results of
requests requires more than _just_ the URL like HTTP does. Instead, the entire
response must be cached. So it doesn't directly allow caching for _web browsers_
but other Dialogue clients can implement it.

> It must have a uniform interface (section 5.1.5).

This is the meat-and-potatoes here, and where most of the real-world
applications will not be up to par. Let's see how Dialogue holds up.

**Identification of resources**: In a RESTful system, resources should have a
unique identifier. Here, we conveniently reuse the concept of URLs (I couldn't
recall it stands for Uniform Resource Locators before writing this).

**Manipulation of resources through representations**: The client doesn't know
about resources directly and thus can't/doesn't edit them; it can only receive
a document that describes what it can send, same as HTML forms.

**Self-descriptive messages**: Every request/response contains all
the information required to act in a turn of conversation, and there's no
implicit state or "side" information as the book calls it. It's up to the user
writing Dialogue 'applications' (conversations) to uphold this.

**Hypermedia As The Engine of Application State (HATEOAS)**: aka _the
hypermedia constraint_. The clients only know generic rules, nothing about the
resources themselves. As such, when someone renders a conversation, the server
will tell them what operations are available. Is the timeslot sold out? Do you
need to pay online in advance? Is the play for adult audiences and/or must you
sign a waiver?
Once a conversation has started, everything _can_ be surfaced via turns in
conversation, but again it's up to the developers to keep it that way.

> It is a layered system (section 5.1.6).

Yes, a Dialogue server can act as an intermediate between another server and a
downstream client. We'll see an example in the clients presented below where we
bridge between Dialogue and HTML.

> Optionally, it can allow for Code-On-Demand (section 5.1.7), that is, scripting.

This is not supported by Dialogue's simplistic protocol.

But enough of the theory, let's get into action.

## Our hypermedia server

A simple server implementation in Go is available [here](https://github.com/tpaschalis/tpaschalis.github.io/tree/master/_dialogue/server). Let's look at the high-level overview.

In `main`, we listen to incoming connections on `:7777` and pass things along a goroutine.
```go
func main() {
	addr := flag.String("addr", ":7777", "address to listen on")
    ln, err := net.Listen("tcp", *addr)
	for {
		conn, err := ln.Accept()
		go handleConn(conn, rt)
	}
}
```

We define the available routes/conversations, alongside their fields and Handler.
```go
func (rt *Router) Handle(verb, pattern string, fields []string, h Handler) {
...
type Handler func(req *Request, params map[string]string) Response
...
func (t *Theatre) Routes() *Router {
	rt := &Router{}
	rt.Handle("ASK", "/", nil, t.landing)
	rt.Handle("ASK", "/tickets", nil, t.landing)
	rt.Handle("ASK", "/performances/{day}/quote", []string{"Number of tickets"}, t.quote)
...
```

Each Handler takes a Request and an optional set of parameters and returns a Response.
```go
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

func (t *Theatre) landing(*Request, map[string]string) Response {
	return Response{Status: "OK", Doc: &Doc{
		Title: "Riverside Theatre",
		Says: []string{
			"Book tickets for Misery.",
			"General admission: $20 per ticket.",
		},
		Options: []Option{
			{Label: performances["friday"], Verb: "ask", URL: "/performances/friday/quote", Fields: []string{"Number of tickets"}},
			{Label: performances["saturday"], Verb: "ask", URL: "/performances/saturday/quote", Fields: []string{"Number of tickets"}},
		},
	}}
}
```

Finally, when returning the response, we take `Doc` as the representation of a
Dialogue document and return it to the user.

```go
type Doc struct {
	Title   string
	Says    []string
	Options []Option
}

func respond(status string, title string, says ...string) Response {
	return Response{Status: status, Doc: &Doc{Title: title, Says: says}}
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
```

## A hypermedia client

Dialogue clients enable humans and machines to consume our toy hypermedia.

Now that the spec, protocol and server are available, clients can take any shape
or form. [Here](https://github.com/tpaschalis/tpaschalis.github.io/tree/master/_dialogue/client) is a small Go implementation of a client; again nothing sophisticated, really.

It reuses the same definitions of document, request and response.
The core loop is the client executing a request, reading the response, and
parsing the output as a Dialogue document.
When rendering the response, it displays the server information and allows the
user to choose their options. Here's the full run.

```bash
$ go run ./client/ -connect localhost:7777 dlg://riverside.theater/tickets

== Riverside Theatre ==
Book tickets for Misery.
General admission: $20 per ticket.

  1) Friday at 19:30
  2) Saturday at 14:00
> 1
Number of tickets: 3

== Review your booking ==
Misery: Friday at 19:30.
3 general-admission tickets.
Total: $60, payable at the venue.
Your tickets are not reserved until you confirm.

  1) Confirm booking
  2) Choose another performance or quantity
> 1
Name: Paschalis
Email address: paschalis@example.com

== Booking confirmed ==
Thank you, Paschalis. Your booking reference is RT-2048.
Misery: Friday at 19:30.
3 general-admission tickets.
Please collect your tickets at the box office.
You will pay $60 when you arrive.
More information will be sent to your e-mail address at paschalis@example.com
```

But now we can do much more! Let's see a number of alternative clients in
action.

#### curl + Telnet

As the simplest thing, we can just pipe stdin into a TCP connection.

```bash
printf 'ASK dlg://riverside.theater/tickets\n\n' | curl -s telnet://localhost:7777
```

The entire flow can look like this
```bash
run() {
  printf "\$ printf '%s' | curl -s telnet://localhost:7777\n" "$1"
  printf "$1" | curl -s "telnet://localhost:7777"
  echo
}

run 'ASK dlg://riverside.theater/tickets\n\n'
run 'ASK dlg://riverside.theater/performances/friday/quote\nfield "Number of tickets" "2"\n\n'
run 'TELL dlg://riverside.theater/offers/q7/book\nfield "Name" "Sam"\nfield "Email address" "thespianSamantha@gmail.com"\n\n'
run 'ASK dlg://riverside.theater/bookings/RT-2048\n\n'
```

#### An LLM agent

We can use `claude -p` to let Claude Code navigate a Dialogue conversation by itself.

```bash
go run ./agent -connect localhost:7777 \
  -goal "Book 2 tickets for the Saturday matinee. Name: Sam, email: thespianSamantha@gmail.com" \
  dlg://riverside.theater/tickets

Goal: Book 2 tickets for the Saturday matinee. Name: Sam, email: thespianSamantha@gmail.com

── Riverside Theatre
   Book tickets for Misery.
   General admission: $20 per ticket.
   1) Friday at 19:30
   2) Saturday at 14:00

agent> 2) Saturday at 14:00  [Number of tickets: 2]
       Saturday at 14:00 is the Saturday matinee; requesting a quote for 2 tickets is the next step toward booking.

── Review your booking
   Misery: Saturday at 14:00.
   2 general-admission tickets.
   Total: $40, payable at the venue.
   Your tickets are not reserved until you confirm.
   1) Confirm booking
   2) Choose another performance or quantity

agent> 1) Confirm booking  [Name: Sam]  [Email address: thespianSamantha@gmail.com]
       Confirming the booking with the provided name and email completes the goal of booking 2 Saturday matinee tickets.
   The agent wants to TELL dlg://riverside.theater/offers/q8/book
     Name = "Sam"
     Email address = "thespianSamantha@gmail.com"
   Allow? [y/N] y
y

── Booking confirmed
   Thank you, Sam. Your booking reference is RT-2049.
   Misery: Saturday at 14:00.
   2 general-admission tickets.
   Please collect your tickets at the box office.
   You will pay $40 when you arrive.
   More information will be sent to your e-mail address at thespianSamantha@gmail.com
   1) Book more tickets

agent> stops: The booking is confirmed (ref RT-2049) for 2 tickets at Saturday 14:00 under Sam, so the goal is done.
```

#### Graphical ATM client

Who says this is only a text hypermedia? How about an old-school ATM graphical interface for this?

<div style="display: grid; grid-template-columns: 1fr 1fr; gap: 8px;">
  <a href="/images/dialogue/atm-landing.png"><img src="/images/dialogue/atm-landing.png" alt="ATM start screen: Friday and Saturday shown next to the side buttons" style="width: 100%;"/></a>
  <a href="/images/dialogue/atm-field.png"><img src="/images/dialogue/atm-field.png" alt="ATM asking for the number of tickets" style="width: 100%;"/></a>
  <a href="/images/dialogue/atm-review.png"><img src="/images/dialogue/atm-review.png" alt="ATM showing the booking review" style="width: 100%;"/></a>
  <a href="/images/dialogue/atm-confirmed.png"><img src="/images/dialogue/atm-confirmed.png" alt="ATM showing the booking confirmation" style="width: 100%;"/></a>
</div>

#### HTML

We can go full circle and serve Dialogue as an HTML document as well.

<div style="display: grid; grid-template-columns: 1fr 1fr; gap: 8px; align-items: start;">
  <a href="/images/dialogue/gateway-landing.png"><img src="/images/dialogue/gateway-landing.png" alt="Web gateway: the theatre's landing page as an HTML form" style="width: 100%;"/></a>
  <a href="/images/dialogue/gateway-review.png"><img src="/images/dialogue/gateway-review.png" alt="Web gateway: the booking review, with the tell option as a POST form" style="width: 100%;"/></a>
  <a href="/images/dialogue/gateway-confirmed.png"><img src="/images/dialogue/gateway-confirmed.png" alt="Web gateway: the booking confirmation after Post/Redirect/Get" style="width: 100%;"/></a>
  <a href="/images/dialogue/gateway-invalid.png"><img src="/images/dialogue/gateway-invalid.png" alt="Web gateway: an INVALID response rendered as a page with an error badge" style="width: 100%;"/></a>
</div>

#### Voice chat

This one is better done as a small recording. It uses macOS' `say` together
with the built-in system dictation tool.

<video controls src="/images/dialogue/voice-client-demo.mov" style="width: 100%;"></video>

## Outro

So where are we going with this?

My main desire was to spell out some of the hypermedia concepts decoupled
from the technologies that we're using on a day-to-day basis.
We covered all four requirements for a hypermedia system, but right now it's
just a toy. Who knows, give it two or three decades and you might see more
Dialogue in the wild (not really).

Hypermedia is a good fit for many of the things that developers deal with on a
daily basis. Taking these concepts and being a little more mindful about
fitting them in your existing stack can help you start reaping
the benefits associated with hypermedia.

But don't discount going a step further.
It's almost 2027, and code is cheaper than ever; not free, but cheap. Defining
a contained, custom-fit protocol, with exactly the functionality you _need_
might be worth considering. HTML/HTTP are the backbone of today's internet, but
you don't always need the decades of features and edge-cases it's built upon.

And last but not least, Merry Christmas, and best of wishes to you and your
loved ones, folks. Peace out!

