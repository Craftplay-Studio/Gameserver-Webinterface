package proto

import (
	"cmp"
	"strings"
)

// Extras of the Trackmania servers: texts, buttons, music and so on. The slave
// shows them itself, so they work with and without a controller.

// TrackWeb is the folder with pictures and songs that players may load.
const TrackWeb = "gsw-web"

// TrackMedia are the kinds of files in that folder.
var TrackMedia = []string{".png", ".jpg", ".jpeg", ".dds", ".ogg", ".mux", ".zip"}

// TrackPair is a command and its answer, a question and its answer, or an
// environment and its mod.
type TrackPair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type TrackButton struct {
	Label  string `json:"label"`
	Icon   string `json:"icon,omitempty"` // a file or an address
	Color  string `json:"color,omitempty"`
	Link   string `json:"link,omitempty"`
	Window string `json:"window,omitempty"` // opens a window with this text instead
	Action string `json:"action,omitempty"` // one of TrackActions, goes before the others
}

// TrackExtras is what the owner sets up. The slave keeps it in the server folder.
type TrackExtras struct {
	Welcome  string        `json:"welcome,omitempty"` // in the chat
	Window   string        `json:"window,omitempty"`  // in a window
	Join     string        `json:"join,omitempty"`
	Leave    string        `json:"leave,omitempty"`
	Messages []string      `json:"messages,omitempty"`
	Every    int           `json:"every,omitempty"` // minutes
	Commands []TrackPair   `json:"commands,omitempty"`
	Buttons  []TrackButton `json:"buttons,omitempty"`
	Place    string        `json:"place,omitempty"`

	Banner       string `json:"banner,omitempty"`
	BannerLink   string `json:"bannerLink,omitempty"`
	BannerAlways bool   `json:"bannerAlways,omitempty"`

	Music     []string    `json:"music,omitempty"`
	Shuffle   bool        `json:"shuffle,omitempty"`
	OverMusic bool        `json:"overMusic,omitempty"` // also on maps with their own music
	Mods      []TrackPair `json:"mods,omitempty"`      // environment and file

	Quiz      []TrackPair `json:"quiz,omitempty"`
	QuizEvery int         `json:"quizEvery,omitempty"` // minutes
	Lottery   int         `json:"lottery,omitempty"`   // coppers after every map

	Page bool `json:"page,omitempty"` // public page with the records

	Admins    []string        `json:"admins,omitempty"` // logins that rule the controller
	Dedimania string          `json:"dedimania,omitempty"`
	Switches  map[string]bool `json:"switches,omitempty"` // plugins of the controller

	// These come from the master on every save.
	Host   string        `json:"host,omitempty"`   // address of the slave for players
	Others []TrackButton `json:"others,omitempty"` // other servers of the owner
	Near   bool          `json:"near,omitempty"`   // show them
}

type TrackSwitch struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	On    bool   `json:"on"`
	Own   bool   `json:"own,omitempty"` // uploaded, so it can be deleted
}

type TrackExtrasState struct {
	TrackExtras
	Files      []Entry       `json:"files"`
	WebPort    int           `json:"webPort"`
	Online     bool          `json:"online"` // the slave talks to the server
	Problem    string        `json:"problem,omitempty"`
	Cup        string        `json:"cup,omitempty"`        // state of the knockout cup
	Controller string        `json:"controller,omitempty"` // the one in use
	Missing    bool          `json:"missing,omitempty"`    // its programs are not on this slave
	Plugins    []TrackSwitch `json:"plugins,omitempty"`
	Log        []string      `json:"log,omitempty"`
}

// TrackController names what to install, "" removes the current one.
type TrackController struct {
	Name string `json:"name"` // trakman, xaseco or pyplanet
}

// ControllerFile is something that can be set up on its own: a file of the
// controller, or an app of PyPlanet ("app:" and its name).
type ControllerFile struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Group string `json:"group"`
}

type ControllerItem struct {
	ID      string   `json:"id"`
	Section string   `json:"section,omitempty"`
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	Hint    string   `json:"hint,omitempty"`
	Kind    string   `json:"kind"` // text, number or bool
	Choices []string `json:"choices,omitempty"`
}

type ControllerConfig struct {
	Files   []ControllerFile `json:"files"`
	File    string           `json:"file,omitempty"`
	Items   []ControllerItem `json:"items,omitempty"`
	Problem string           `json:"problem,omitempty"`
	Edit    string           `json:"edit,omitempty"` // path for the text editor
}

type ControllerSave struct {
	File   string            `json:"file"`
	Values map[string]string `json:"values"`
}

// ControllerUpload says what became of an uploaded plugin.
type ControllerUpload struct {
	Message string `json:"message"`
}

// MaxPlugin is the largest upload of a plugin.
const MaxPlugin = 32 << 20

// TrackActions are things a button can do without a link or a text.
var TrackActions = []string{"records", "players", "maps", "online", "commands", "skip", "restart"}

type TrackRecord struct {
	Rank int    `json:"rank"`
	Name string `json:"name"`
	Time int    `json:"time"` // milliseconds
	Date int64  `json:"date"`
}

type TrackRecordMap struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Records int    `json:"records"`
	Best    int    `json:"best"`
	Holder  string `json:"holder"`
}

type TrackVisitor struct {
	Name    string `json:"name"`
	Records int    `json:"records"`
	Firsts  int    `json:"firsts"`
	Wins    int    `json:"wins"`
	Played  int    `json:"played"` // seconds
	Seen    int64  `json:"seen"`
}

// TrackRecords comes from the database of the controller.
type TrackRecords struct {
	Maps    []TrackRecordMap `json:"maps"`
	Map     int64            `json:"map"`
	Records []TrackRecord    `json:"records"`
	Players []TrackVisitor   `json:"players"`
}

var (
	TrackPlaces = []string{"right-top", "right-middle", "right-bottom", "left-top", "left-middle", "left-bottom", "top", "bottom"}
	TrackEnvs   = []string{"Stadium", "Speed", "Alpine", "Bay", "Coast", "Island", "Rally"}
)

const TrackButtonWidth, TrackButtonHeight = 14.0, 3.6

// TrackSpot is the upper left corner of button i of n. The screen has 128 by 96
// units with the middle at 0.
func TrackSpot(place string, i, n int) (x, y float64) {
	const w, h, gap = TrackButtonWidth, TrackButtonHeight, 0.4
	switch place {
	case "top", "bottom":
		const row = 8
		inRow := min(n-i/row*row, row)
		x = -(float64(inRow)*(w+gap)-gap)/2 + float64(i%row)*(w+gap)
		y = 47.5 - float64(i/row)*(h+gap)
		if place == "bottom" {
			y = -36 + float64(i/row)*(h+gap)
		}
		return x, y
	}
	x = 63.5 - w
	side, height, _ := strings.Cut(cmp.Or(place, "right-middle"), "-")
	if side == "left" {
		x = -63.5
	}
	total := float64(n)*(h+gap) - gap
	switch height {
	case "top":
		y = 40
	case "bottom":
		y = -34 + total
	default:
		y = total / 2
	}
	return x, y - float64(i)*(h+gap)
}
