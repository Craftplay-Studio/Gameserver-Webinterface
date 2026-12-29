package master

import (
	"cmp"
	"encoding/base32"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/cmdline"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

var (
	maxPlayersOption = regexp.MustCompile(`MaxPlayers=\d+`)
	adminPassword    = regexp.MustCompile(`ServerAdminPassword=([^?"'\s]+)`)
)

// withSlots puts the number of slots into the start command. The stored command
// stays as it is, so that the slots cannot be changed by editing it.
func withSlots(command, flag string, slots int) string {
	n := strconv.Itoa(slots)
	switch {
	case strings.HasPrefix(flag, "?"): // part of the ARK map argument
		if maxPlayersOption.MatchString(command) {
			return maxPlayersOption.ReplaceAllString(command, "MaxPlayers="+n)
		}
		return strings.Replace(command, "?Port=", "?MaxPlayers="+n+"?Port=", 1)
	case strings.HasSuffix(flag, "="): // one argument, Satisfactory
		if i := strings.Index(command, flag); i >= 0 {
			rest := command[i+len(flag):]
			return command[:i+len(flag)] + n + strings.TrimLeft(rest, "0123456789")
		}
		return command + " " + flag + n
	}
	if out, err := cmdline.SetArg(command, flag, n); err == nil {
		return out
	}
	return command
}

const bf2RCON = "admin/default.cfg"

// rconPort and rconPassword are derived, so that they need no storage.
func rconPort(v serverRow) int { return 30000 + int(v.ID%30000) }

func (w *Web) rconPassword(v serverRow) string {
	return base32.StdEncoding.EncodeToString(w.store.derive("rcon " + strconv.FormatInt(v.ID, 10)))[:20]
}

// iniValue reads one value of a configuration file, "" if it is not there.
func iniValue(v serverRow, format, file, key string) string {
	var f proto.File
	if slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/file?path="+url.QueryEscape(expandID(v, file)), nil, &f) != nil {
		return ""
	}
	value, _ := settings.Get(format, f.Content, key)
	return value
}

// rcon returns the remote console of a server, nil if commands are typed into
// its terminal.
func (w *Web) rcon(v serverRow) *proto.RCON {
	r := &proto.RCON{Port: rconPort(v)}
	switch v.Game.RCON {
	case "ark":
		if m := adminPassword.FindStringSubmatch(v.Command); m != nil {
			r.Password = m[1]
		} else {
			r.Password = iniValue(v, settings.Ini, v.Game.Files[0], "ServerAdminPassword")
		}
	case "palworld":
		if r.Password = iniValue(v, settings.Tuple, v.Game.Files[0], "AdminPassword"); r.Password == "" {
			r.Password = w.rconPassword(v)
		}
	case "bf2":
		r.Kind, r.Password = "bf2", iniValue(v, settings.Ini, bf2RCON, "password")
	default:
		return nil
	}
	return r
}

func (w *Web) startRequest(v serverRow) proto.StartRequest {
	vars := map[string]string{"ID": strconv.FormatInt(v.ID, 10), "NAME": v.GameName}
	for k, p := range v.Ports {
		vars[k] = strconv.Itoa(p)
	}
	vars["SLOTS"] = strconv.Itoa(cmp.Or(v.Slots, v.Game.DefaultSlots, 1))
	vars["HEAP"] = strconv.Itoa(v.RAMMB * 4 / 5) // Java needs memory beside its heap
	req := proto.StartRequest{Command: v.Command, Vars: vars, Env: v.Game.Env, MemoryMB: v.RAMMB, Dir: v.Game.Dir, QueryKind: v.Game.QueryKind, Wine: v.Game.Wine, Stop: v.Game.Stop, Screen: v.Game.Screen, Host: v.Slave.Host}
	for _, f := range initFiles(v) {
		if f.CopyFrom == "" {
			req.Init = append(req.Init, f)
		}
	}
	set := func(file, format, section, key, value string, create bool) {
		req.Set = append(req.Set, proto.Setting{Path: expandID(v, file), Format: format, Section: section, Key: key, Value: value, Create: create})
	}
	for _, p := range v.Game.PortSettings {
		section, key := splitKey(p.Key)
		set(p.File, p.Format, section, key, strconv.Itoa(v.Ports[p.Var]), false)
	}
	if v.Slots > 0 {
		if v.Game.SlotFlag != "" {
			req.Command = withSlots(req.Command, v.Game.SlotFlag, v.Slots)
		}
		if s := v.Game.SlotSetting; s != nil {
			section, key := splitKey(s.Key)
			set(s.File, s.Format, section, key, strconv.Itoa(v.Slots), false)
		}
	}
	switch v.Game.RCON {
	case "ark":
		req.Set = append(req.Set, proto.Setting{Path: v.Game.Files[0], Format: settings.Ini, Section: "SessionSettings", Key: "SessionName",
			Value: strings.ReplaceAll(v.GameName, `"`, ""), Create: true, Default: true})
		set(v.Game.Files[0], settings.Ini, "ServerSettings", "RCONEnabled", "True", true)
		set(v.Game.Files[0], settings.Ini, "ServerSettings", "RCONPort", strconv.Itoa(rconPort(v)), true)
	case "palworld":
		set(v.Game.Files[0], settings.Tuple, "", "RCONEnabled", "True", false)
		set(v.Game.Files[0], settings.Tuple, "", "RCONPort", strconv.Itoa(rconPort(v)), false)
		set(v.Game.Files[0], settings.Tuple, "", "AdminPassword", w.rcon(v).Password, false)
	}
	if v.Game.RCON == "bf2" {
		set(bf2RCON, settings.Ini, "", "port", strconv.Itoa(rconPort(v)), true)
		// Without a password everybody in the game would be an administrator.
		req.Set = append(req.Set, proto.Setting{Path: bf2RCON, Format: settings.Ini, Key: "password", Value: w.rconPassword(v), Create: true, Default: true})
	}
	if v.Game.RCON == "trackmania" {
		file := v.Game.Files[0]
		req.QueryPort, req.QueryPassword = rconPort(v), w.rconPassword(v)
		set(file, settings.Elem, "", "system_config>xmlrpc_port", strconv.Itoa(rconPort(v)), false)
		set(file, settings.Elem, "", "system_config>xmlrpc_allowremote", "False", false)
		// Every account needs a password of its own, other servers of this
		// slave can reach the port.
		for i, p := range []string{w.rconPassword(v), newSecret(), newSecret()} {
			set(file, settings.Elem, "", fmt.Sprintf("authorization_levels>level#%d>password", i+1), p, false)
		}
		// The game does not start without a name.
		req.Set = append(req.Set, proto.Setting{Path: file, Format: settings.Elem, Key: "server_options>name", Value: v.GameName, Default: true})
	}
	if v.Game.Cluster {
		req.Cluster = v.ClusterKey
	}
	if q := v.Game.Query; q != "" {
		req.QueryPort = v.Ports[q] + v.Game.QueryOffset
	}
	return req
}
