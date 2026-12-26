package slave

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Where the games look for their mods follows LinuxGSM (MIT license), for ARK
// ark-server-tools (MIT license).

const arkMods = "ShooterGame/Content/Mods"

// placeMod moves a downloaded item to its place and notes what it put where.
func placeMod(root *os.Root, content string, m *installedMod) error {
	id := strconv.FormatUint(m.ID, 10)
	switch m.Kind {
	case proto.ModsArk:
		m.Files = []string{arkMods + "/" + id, arkMods + "/" + id + ".mod"}
		var err error
		m.Maps, err = placeArk(root, content, id)
		return err
	case proto.ModsDir, proto.ModsBaro, proto.ModsPlugin:
		name := id
		if m.Kind == proto.ModsPlugin {
			entries, err := fs.ReadDir(root.FS(), content)
			if err != nil {
				return err
			}
			if len(entries) == 1 && entries[0].IsDir() {
				name = entries[0].Name()
				content += "/" + name
			}
		}
		to := path.Join(m.Path, name)
		m.Files = []string{to}
		return moveMod(root, content, to)
	}
	entries, err := fs.ReadDir(root.FS(), content)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() {
			continue
		}
		to := ""
		ext := strings.ToLower(path.Ext(name))
		switch {
		case m.Kind == proto.ModsConan && ext == ".pak":
			to = name
			m.Names = append(m.Names, name)
		case m.Kind == proto.ModsPak && ext == ".pak":
			to = id + "-" + name
		case m.Kind == proto.ModsVPK && (ext == ".vpk" || strings.HasSuffix(name, "_legacy.bin")):
			to = id + ".vpk" // older items have no proper name
		default:
			continue
		}
		to = path.Join(m.Path, to)
		m.Files = append(m.Files, to)
		if err := moveMod(root, path.Join(content, name), to); err != nil {
			return err
		}
	}
	if len(m.Files) == 0 {
		return errors.New("Darin ist keine Datei, die der Server laden kann")
	}
	return nil
}

func moveMod(root *os.Root, from, to string) error {
	if err := root.MkdirAll(path.Dir(to), 0o750); err != nil {
		return err
	}
	if err := root.RemoveAll(to); err != nil {
		return err
	}
	return root.Rename(from, to)
}

// placeArk unpacks a mod of ARK: Survival Evolved. In the Workshop the files
// are compressed, and the .mod file that names the content is missing.
func placeArk(root *os.Root, content, id string) (maps []string, err error) {
	for _, d := range []string{"/WindowsNoEditor", "/LinuxNoEditor"} { // both work on Linux
		if _, err := root.Stat(content + d + "/mod.info"); err == nil {
			content += d
			break
		}
	}
	info, err := root.ReadFile(content + "/mod.info")
	if err != nil {
		return nil, errors.New("Das ist keine Mod für den Server, mod.info fehlt")
	}
	name, maps, err := arkInfo(info)
	if err != nil {
		return nil, err
	}
	stage := arkMods + "/" + id + ".neu"
	if err := root.RemoveAll(stage); err != nil {
		return nil, err
	}
	defer root.RemoveAll(stage)
	err = fs.WalkDir(root.FS(), content, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := stage + strings.TrimPrefix(p, content)
		switch {
		case d.IsDir():
			return root.MkdirAll(to, 0o750)
		case !d.Type().IsRegular() || strings.HasSuffix(p, ".z.uncompressed_size"):
			return nil
		case strings.HasSuffix(p, ".z"):
			if err := inflateArk(root, p, strings.TrimSuffix(to, ".z")); err != nil {
				return fmt.Errorf("%s: %w", path.Base(p), err)
			}
			return nil
		}
		return root.Rename(p, to)
	})
	if err != nil {
		return nil, err
	}
	if err := moveMod(root, stage, arkMods+"/"+id); err != nil {
		return nil, err
	}
	return maps, writeArkMod(root, arkMods+"/"+id, id, name, maps)
}

// writeArkMod makes the .mod file next to the folder of a mod.
func writeArkMod(root *os.Root, folder, id, name string, maps []string) error {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return err
	}
	mod := arkModFile(uint32(n), id, name, maps)
	if meta, err := root.ReadFile(folder + "/modmeta.info"); err == nil {
		mod = append(mod, meta...)
	} else {
		mod = append(mod, "\x01\x00\x00\x00\x08\x00\x00\x00ModType\x00\x02\x00\x00\x001\x00"...)
	}
	return root.WriteFile(folder+".mod", mod, 0o640)
}

// arkInfo reads mod.info: the name and the maps, as strings with their length.
func arkInfo(b []byte) (name string, maps []string, err error) {
	next := func() (n uint32) {
		if len(b) < 4 {
			err = errors.New("mod.info ist unvollständig")
			return 0
		}
		n = binary.LittleEndian.Uint32(b)
		b = b[4:]
		return n
	}
	text := func() string {
		n := next()
		if err != nil || n == 0 || uint64(n) > uint64(len(b)) {
			err = errors.New("mod.info ist unvollständig")
			return ""
		}
		s := string(b[:n-1])
		b = b[n:]
		return s
	}
	name = text()
	count := next()
	for i := uint32(0); i < count && err == nil; i++ {
		maps = append(maps, text())
	}
	return name, maps, err
}

func arkModFile(id uint32, folder, name string, maps []string) []byte {
	var b bytes.Buffer
	number := func(n uint32) { _ = binary.Write(&b, binary.LittleEndian, n) }
	text := func(s string) {
		number(uint32(len(s) + 1))
		b.WriteString(s + "\x00")
	}
	number(id)
	number(0)
	text(name)
	text("../../../ShooterGame/Content/Mods/" + folder)
	number(uint32(len(maps)))
	for _, m := range maps {
		text(m)
	}
	b.WriteString("\x33\xff\x22\xff\x02\x00\x00\x00\x01")
	return b.Bytes()
}

// inflateArk unpacks a .z file: a header, the sizes of all blocks and then the
// blocks, each a zlib stream.
func inflateArk(root *os.Root, from, to string) error {
	in, err := root.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	r := bufio.NewReaderSize(in, 256<<10)
	var head struct{ Magic, Block, Packed, Size uint64 }
	if err := binary.Read(r, binary.LittleEndian, &head); err != nil || head.Magic != 0x9E2A83C1 {
		return errors.New("unbekanntes Format")
	}
	const most = 64 << 20 // of one block, usually 128 KB
	type block struct{ Packed, Size uint64 }
	var blocks []block
	var packed, size uint64
	for packed < head.Packed {
		var x block
		if err := binary.Read(r, binary.LittleEndian, &x); err != nil || x.Packed == 0 || x.Packed > most || x.Size > most {
			return errors.New("die Datei ist beschädigt")
		}
		packed += x.Packed
		size += x.Size
		blocks = append(blocks, x)
	}
	if packed != head.Packed || size != head.Size {
		return errors.New("die Datei ist beschädigt")
	}
	out, err := root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	err = func() error {
		for _, x := range blocks {
			part := io.LimitReader(r, int64(x.Packed))
			z, err := zlib.NewReader(part)
			if err != nil {
				return err
			}
			n, err := io.Copy(out, io.LimitReader(z, int64(x.Size)+1))
			if err != nil {
				return err
			}
			if n != int64(x.Size) {
				return errors.New("die Datei ist beschädigt")
			}
			if _, err := io.Copy(io.Discard, part); err != nil {
				return err
			}
		}
		return nil
	}()
	return errors.Join(err, out.Close())
}

// modArgs adds the mods to the start command of the games that expect them
// there. The stored command stays as it is.
func (a *Agent) modArgs(id int64, argv []string) []string {
	mods := a.loadMods(id)
	if len(mods) == 0 || len(argv) == 0 {
		return argv
	}
	argv = slices.Clone(argv)
	add := func(arg string) {
		if !slices.Contains(argv, arg) {
			argv = append(argv, arg)
		}
	}
	switch m := mods[0]; m.Kind {
	case proto.ModsArk:
		ids := modIDs(mods)
		at := slices.IndexFunc(argv, func(s string) bool { return strings.Contains(s, "?") })
		if at < 0 {
			break
		}
		// Mods that somebody entered by hand are loaded first.
		var own []string
		if ini, err := readConfig(a.serverDir(id), arkSettings); err == nil {
			for line := range strings.Lines(ini) {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ActiveMods="); ok {
					own = append(own, strings.Split(v, ",")...)
				}
			}
		}
		var parts []string
		for i, p := range strings.Split(argv[at], "?") {
			if v, ok := strings.CutPrefix(p, "GameModIds="); ok && i > 0 {
				own = append(own, strings.Split(v, ",")...)
			} else {
				parts = append(parts, p)
			}
		}
		parts = append(parts, "GameModIds="+strings.Join(withOwn(own, ids, nil), ","))
		argv[at] = strings.Join(parts, "?")
	case proto.ModsArg:
		own := []string{}
		argv = slices.DeleteFunc(argv, func(s string) bool {
			v, ok := strings.CutPrefix(s, "-mod=")
			if ok {
				own = append(own, strings.Split(strings.Trim(v, `"`), ",")...)
			}
			return ok
		})
		add("-mod=" + strings.Join(withOwn(own, modIDs(mods), nil), ","))
	case proto.ModsHurt:
		if at := slices.Index(argv, "-exec"); at >= 0 && at+1 < len(argv) {
			for _, x := range modIDs(mods) {
				if c := ";loadmod " + x; !strings.Contains(argv[at+1]+";", c+";") {
					argv[at+1] += c
				}
			}
		}
	case proto.ModsIDs: // Insurgency and Day of Infamy
		add("-workshop")
		if !slices.Contains(argv, "+sv_workshop_enabled") {
			argv = append(argv, "+sv_workshop_enabled", "1")
		}
	}
	return argv
}

// withOwn joins the entries that were made by hand with ours, in our order.
func withOwn(have, ours, dropped []string) []string {
	var out []string
	for _, h := range have {
		if h = strings.TrimSpace(h); h != "" && !slices.Contains(ours, h) && !slices.Contains(dropped, h) && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return append(out, ours...)
}
