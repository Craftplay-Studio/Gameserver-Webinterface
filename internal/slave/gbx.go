package slave

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// GBXRemote is the remote control of Trackmania servers: XML-RPC with a small
// header instead of HTTP.

const (
	gbxHello    = "GBXRemote 2"
	gbxMaxSize  = 16 << 20
	gbxPatience = 25 * time.Second
)

type gbx struct {
	conn   net.Conn
	r      *bufio.Reader
	handle uint32
	// keep makes the connection stay open and collect events.
	keep   bool
	events []gbxEvent
}

// gbxEvent is something the game reports without being asked.
type gbxEvent struct {
	name string // without the part before the dot
	args []any
}

// gbxError is an error that the game reports.
type gbxError struct {
	method, text string
}

func (e gbxError) Error() string { return "Trackmania meldet: " + e.text + " (" + e.method + ")" }

func dialGBX(port int) (*gbx, error) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 3*time.Second)
	if err != nil {
		return nil, errors.New("Der Server nimmt noch keine Befehle an. Startet er gerade, versuche es gleich noch einmal")
	}
	_ = conn.SetDeadline(time.Now().Add(gbxPatience))
	g := &gbx{conn: conn, r: bufio.NewReader(conn), handle: 1 << 31}
	hello := make([]byte, 4+len(gbxHello))
	if _, err := io.ReadFull(g.r, hello); err != nil || binary.LittleEndian.Uint32(hello) != uint32(len(gbxHello)) || string(hello[4:]) != gbxHello {
		conn.Close()
		return nil, errors.New("Auf dem Steuerungsport antwortet kein Trackmania-Server")
	}
	return g, nil
}

func (g *gbx) Close() error { return g.conn.Close() }

// call runs a method and returns its value: string, int, bool, float64, []any
// or map[string]any.
func (g *gbx) call(method string, args ...any) (any, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header + "<methodCall><methodName>" + method + "</methodName><params>")
	for _, a := range args {
		b.WriteString("<param>")
		if err := writeValue(&b, a); err != nil {
			return nil, err
		}
		b.WriteString("</param>")
	}
	b.WriteString("</params></methodCall>")

	if g.keep {
		_ = g.conn.SetDeadline(time.Now().Add(gbxPatience))
	}
	g.handle++
	msg := binary.LittleEndian.AppendUint32(nil, uint32(b.Len()))
	msg = binary.LittleEndian.AppendUint32(msg, g.handle)
	if _, err := g.conn.Write(append(msg, b.Bytes()...)); err != nil {
		return nil, err
	}
	for {
		handle, body, err := g.read()
		if err != nil {
			return nil, err
		}
		if handle != g.handle {
			g.remember(body)
			continue
		}
		return parseResponse(method, body)
	}
}

func (g *gbx) read() (uint32, []byte, error) {
	var head [8]byte
	if _, err := io.ReadFull(g.r, head[:]); err != nil {
		return 0, nil, fmt.Errorf("der Trackmania-Server antwortet nicht: %w", err)
	}
	size := binary.LittleEndian.Uint32(head[:])
	if size > gbxMaxSize {
		return 0, nil, errors.New("die Antwort des Trackmania-Servers ist zu groß")
	}
	body := make([]byte, size)
	_, err := io.ReadFull(g.r, body)
	return binary.LittleEndian.Uint32(head[4:]), body, err
}

func (g *gbx) remember(body []byte) {
	if !g.keep || len(g.events) >= 5000 {
		return
	}
	var c struct {
		Method string     `xml:"methodName"`
		Params []xmlValue `xml:"params>param>value"`
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = false
	if d.Decode(&c) != nil || c.Method == "" {
		return
	}
	e := gbxEvent{name: c.Method[strings.LastIndexByte(c.Method, '.')+1:]}
	for _, p := range c.Params {
		v, err := p.plain()
		if err != nil {
			return
		}
		e.args = append(e.args, v)
	}
	g.events = append(g.events, e)
}

// next returns the next event, or nil if none comes in time.
func (g *gbx) next(wait time.Duration) (*gbxEvent, error) {
	if len(g.events) == 0 {
		_ = g.conn.SetReadDeadline(time.Now().Add(wait))
		// Peek leaves the start of a message in the buffer.
		if _, err := g.r.Peek(8); err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return nil, nil
			}
			return nil, err
		}
		_ = g.conn.SetReadDeadline(time.Now().Add(gbxPatience))
		_, body, err := g.read()
		if err != nil {
			return nil, err
		}
		g.remember(body)
	}
	if len(g.events) == 0 {
		return nil, nil
	}
	e := g.events[0]
	g.events = g.events[1:]
	return &e, nil
}

func writeValue(b *bytes.Buffer, v any) error {
	b.WriteString("<value>")
	switch v := v.(type) {
	case string:
		b.WriteString("<string>")
		_ = xml.EscapeText(b, []byte(v))
		b.WriteString("</string>")
	case int:
		fmt.Fprintf(b, "<int>%d</int>", v)
	case bool:
		n := 0
		if v {
			n = 1
		}
		fmt.Fprintf(b, "<boolean>%d</boolean>", n)
	case float64:
		fmt.Fprintf(b, "<double>%s</double>", strconv.FormatFloat(v, 'f', -1, 64))
	case []any:
		b.WriteString("<array><data>")
		for _, x := range v {
			if err := writeValue(b, x); err != nil {
				return err
			}
		}
		b.WriteString("</data></array>")
	case map[string]any:
		b.WriteString("<struct>")
		for k, x := range v {
			b.WriteString("<member><name>")
			_ = xml.EscapeText(b, []byte(k))
			b.WriteString("</name>")
			if err := writeValue(b, x); err != nil {
				return err
			}
			b.WriteString("</member>")
		}
		b.WriteString("</struct>")
	default:
		return fmt.Errorf("%T passt nicht in XML-RPC", v)
	}
	b.WriteString("</value>")
	return nil
}

type xmlValue struct {
	Text    string  `xml:",chardata"`
	String  *string `xml:"string"`
	Int     *string `xml:"int"`
	I4      *string `xml:"i4"`
	Boolean *string `xml:"boolean"`
	Double  *string `xml:"double"`
	Base64  *string `xml:"base64"`
	Array   *struct {
		Value []xmlValue `xml:"data>value"`
	} `xml:"array"`
	Struct *struct {
		Member []struct {
			Name  string   `xml:"name"`
			Value xmlValue `xml:"value"`
		} `xml:"member"`
	} `xml:"struct"`
}

func (v xmlValue) plain() (any, error) {
	number := func(s string) (any, error) { return strconv.Atoi(strings.TrimSpace(s)) }
	switch {
	case v.String != nil:
		return *v.String, nil
	case v.Int != nil:
		return number(*v.Int)
	case v.I4 != nil:
		return number(*v.I4)
	case v.Boolean != nil:
		return strings.TrimSpace(*v.Boolean) == "1", nil
	case v.Double != nil:
		return strconv.ParseFloat(strings.TrimSpace(*v.Double), 64)
	case v.Base64 != nil:
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(*v.Base64), ""))
		return string(b), err
	case v.Array != nil:
		out := make([]any, 0, len(v.Array.Value))
		for _, x := range v.Array.Value {
			p, err := x.plain()
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	case v.Struct != nil:
		out := map[string]any{}
		for _, m := range v.Struct.Member {
			p, err := m.Value.plain()
			if err != nil {
				return nil, err
			}
			out[m.Name] = p
		}
		return out, nil
	}
	return v.Text, nil
}

func parseResponse(method string, body []byte) (any, error) {
	var r struct {
		Params []xmlValue `xml:"params>param>value"`
		Fault  *xmlValue  `xml:"fault>value"`
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = false
	if err := d.Decode(&r); err != nil {
		return nil, fmt.Errorf("die Antwort des Trackmania-Servers ist unlesbar: %w", err)
	}
	if r.Fault != nil {
		f, _ := r.Fault.plain()
		m, _ := f.(map[string]any)
		text, _ := m["faultString"].(string)
		return nil, gbxError{method, text}
	}
	if len(r.Params) == 0 {
		return nil, nil
	}
	return r.Params[0].plain()
}
