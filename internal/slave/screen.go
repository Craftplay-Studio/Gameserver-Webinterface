package slave

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"golang.org/x/sys/unix"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Some Windows programs ask something in a window, for example for a product
// key. They get a virtual screen (Xvfb) inside the sandbox of the server. The
// process around the server offers it on a socket next to the log, and the
// agent passes pictures and input on.

const (
	screenWidth, screenHeight = 1024, 768
	maxPicture                = 8 << 20
)

var errNoScreen = errors.New("Der Bildschirm ist nur da, solange der Server läuft")

// screen is the side inside the sandbox.
type screen struct {
	mu   sync.Mutex
	conn *xgb.Conn
	root xproto.Window
	keys keyboard
}

// startScreen starts the virtual screen. It returns the name for DISPLAY.
func startScreen(socket string) (string, func(), error) {
	program, err := exec.LookPath("Xvfb")
	if err != nil {
		return "", nil, errors.New("Auf dem Slave fehlt der virtuelle Bildschirm. Einmalig als root: apt install xvfb 7zip libfontconfig1")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return "", nil, err
	}
	defer r.Close()
	cmd := exec.Command(program, "-displayfd", "3", "-screen", "0", fmt.Sprintf("%dx%dx24", screenWidth, screenHeight),
		"-nolisten", "tcp", "-nolisten", "local")
	cmd.ExtraFiles = []*os.File{w}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return "", nil, err
	}
	end := func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	_ = r.SetReadDeadline(time.Now().Add(20 * time.Second))
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		end()
		return "", nil, errors.New("der virtuelle Bildschirm startet nicht")
	}
	display := ":" + strings.TrimSpace(line)
	s, err := openScreen(display)
	if err != nil {
		end()
		return "", nil, fmt.Errorf("virtueller Bildschirm: %w", err)
	}
	_ = os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		s.conn.Close()
		end()
		return "", nil, err
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return display, func() {
		_ = srv.Close()
		s.conn.Close()
		end()
	}, nil
}

func openScreen(display string) (*screen, error) {
	xgb.Logger.SetOutput(io.Discard)
	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, err
	}
	if err := xtest.Init(c); err != nil {
		c.Close()
		return nil, err
	}
	s := &screen{conn: c, root: xproto.Setup(c).DefaultScreen(c).Root}
	if err := s.keys.load(c); err != nil {
		c.Close()
		return nil, err
	}
	return s, nil
}

func (s *screen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodGet {
		b, err := s.picture()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(b)
		return
	}
	var in proto.ScreenInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.input(in); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *screen) picture() ([]byte, error) {
	x, err := xproto.GetImage(s.conn, xproto.ImageFormatZPixmap, xproto.Drawable(s.root), 0, 0, screenWidth, screenHeight, 0xffffffff).Reply()
	if err != nil {
		return nil, err
	}
	if len(x.Data) < screenWidth*screenHeight*4 {
		return nil, errors.New("unerwartetes Bildformat")
	}
	img := image.NewRGBA(image.Rect(0, 0, screenWidth, screenHeight))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = x.Data[i+2], x.Data[i+1], x.Data[i], 255
	}
	var b bytes.Buffer
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
	return b.Bytes(), err
}

func (s *screen) fake(kind, detail byte, x, y int) error {
	return xtest.FakeInputChecked(s.conn, kind, detail, 0, s.root, int16(x), int16(y), 0).Check()
}

func (s *screen) input(in proto.ScreenInput) error {
	if in.Button > 0 {
		x, y := min(max(in.X, 0), screenWidth-1), min(max(in.Y, 0), screenHeight-1)
		if err := s.fake(xproto.MotionNotify, 0, x, y); err != nil {
			return err
		}
		times := 1
		if in.Double {
			times = 2
		}
		for range times {
			time.Sleep(40 * time.Millisecond)
			if err := errors.Join(s.fake(xproto.ButtonPress, byte(in.Button), 0, 0), s.fake(xproto.ButtonRelease, byte(in.Button), 0, 0)); err != nil {
				return err
			}
		}
	}
	for _, r := range in.Text {
		if err := s.typeSym(xproto.Keysym(r)); err != nil {
			return err
		}
	}
	if in.Key == "Alt+F4" {
		alt := s.keys.find(0xffe9)
		return errors.Join(s.fake(xproto.KeyPress, alt.code, 0, 0), s.typeSym(0xffc1), s.fake(xproto.KeyRelease, alt.code, 0, 0))
	}
	if sym := screenKeys[in.Key]; sym != 0 {
		return s.typeSym(sym)
	}
	return nil
}

var screenKeys = map[string]xproto.Keysym{"Enter": 0xff0d, "Tab": 0xff09, "Escape": 0xff1b, "Backspace": 0xff08,
	"Delete": 0xffff, "Up": 0xff52, "Down": 0xff54, "Left": 0xff51, "Right": 0xff53}

func (s *screen) typeSym(sym xproto.Keysym) error {
	k := s.keys.find(sym)
	if k.code == 0 {
		return errors.New("diese Taste gibt es nicht")
	}
	shift := s.keys.find(0xffe1)
	if k.shift {
		if err := s.fake(xproto.KeyPress, shift.code, 0, 0); err != nil {
			return err
		}
	}
	err := errors.Join(s.fake(xproto.KeyPress, k.code, 0, 0), s.fake(xproto.KeyRelease, k.code, 0, 0))
	if k.shift {
		err = errors.Join(err, s.fake(xproto.KeyRelease, shift.code, 0, 0))
	}
	time.Sleep(12 * time.Millisecond)
	return err
}

type keystroke struct {
	code  byte
	shift bool
}

type keyboard struct {
	first byte
	per   int
	syms  []xproto.Keysym
}

func (k *keyboard) load(c *xgb.Conn) error {
	setup := xproto.Setup(c)
	k.first = byte(setup.MinKeycode)
	m, err := xproto.GetKeyboardMapping(c, setup.MinKeycode, byte(setup.MaxKeycode-setup.MinKeycode+1)).Reply()
	if err != nil {
		return err
	}
	k.per, k.syms = int(m.KeysymsPerKeycode), m.Keysyms
	return nil
}

// find returns the key for a character of the US layout. Wine ignores the
// extra keys behind the usual ones, some of which carry brackets.
func (k *keyboard) find(sym xproto.Keysym) keystroke {
	for column := range min(2, k.per) {
		for i := column; i < min(len(k.syms), k.per*128); i += k.per {
			if k.syms[i] == sym {
				return keystroke{k.first + byte(i/k.per), column == 1}
			}
		}
	}
	return keystroke{}
}

// --- agent ---

func (a *Agent) screenSocket(id int64) string {
	return filepath.Join(a.logDir(id), "screen.sock")
}

// screenClient talks to the socket of a server. The server can replace that
// file, so only a socket is opened, never what a link points to.
func screenClient(path string) (*http.Client, error) {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errNoScreen
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK {
		unix.Close(fd)
		return nil, errNoScreen
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			defer unix.Close(fd)
			var d net.Dialer
			return d.DialContext(ctx, "unix", "/proc/self/fd/"+strconv.Itoa(fd))
		}}}, nil
}

func (a *Agent) screen(w http.ResponseWriter, r *http.Request, id int64) {
	var in proto.ScreenInput
	if r.Method == http.MethodPost {
		if !decode(w, r, &in) {
			return
		}
		if strings.ContainsFunc(in.Text, func(r rune) bool { return r < ' ' || r > '~' }) {
			fail(w, http.StatusBadRequest, "Hier gehen nur Zeichen ohne Umlaute")
			return
		}
		if len(in.Text) > 500 || in.Button < 0 || in.Button > 3 || in.Key != "" && !slices.Contains(proto.ScreenKeys, in.Key) {
			fail(w, http.StatusBadRequest, "ungültige Eingabe")
			return
		}
	}
	b, err := func() ([]byte, error) {
		if a.runner.State(id) != proto.StateRunning {
			return nil, errNoScreen
		}
		c, err := screenClient(a.screenSocket(id))
		if err != nil {
			return nil, err
		}
		var resp *http.Response
		if r.Method == http.MethodPost {
			body, _ := json.Marshal(in)
			resp, err = c.Post("http://screen/", "application/json", bytes.NewReader(body))
		} else {
			resp, err = c.Get("http://screen/")
		}
		if err != nil {
			return nil, errNoScreen
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, errors.New("Der Bildschirm antwortet mit einem Fehler")
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxPicture))
	}()
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(b)
}
