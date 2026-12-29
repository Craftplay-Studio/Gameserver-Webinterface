package games

import (
	"strconv"
	"strings"
)

// storeApps are the games in the Steam shop, by template. Servers have App-IDs
// of their own, and those come without pictures.
var storeApps = map[string]int{
	"7dtd":         251570,  // 7 Days to Die
	"ac":           244210,  // Assetto Corsa
	"af":           427410,  // Abiotic Factor
	"ahl2":         977050,  // Action: Source
	"ark":          346110,  // ARK: Survival Evolved
	"arma3":        107410,  // Arma 3
	"armar":        1874880, // Arma Reforger
	"asa":          2399830, // ARK: Survival Ascended
	"aska":         1898300, // ASKA
	"astro":        361420,  // ASTRONEER
	"ats":          270880,  // American Truck Simulator
	"av":           445220,  // Avorion
	"bb2":          346330,  // BrainBread 2
	"bd":           632730,  // Base Defense
	"beammp":       284160,  // BeamMP (BeamNG.drive)
	"bmdm":         362890,  // Black Mesa: Deathmatch
	"bo":           296300,  // Ballistic Overkill
	"bs":           225600,  // Blade Symphony
	"bt":           602960,  // Barotrauma
	"cc":           355180,  // Codename CURE
	"ce":           440900,  // Conan Exiles
	"ck":           1621690, // Core Keeper
	"cmw":          219640,  // Chivalry: Medieval Warfare
	"cod4":         7940,    // Call of Duty 4: Modern Warfare
	"codwaw":       10090,   // Call of Duty: World at War
	"col":          366090,  // Colony Survival
	"cs":           10,      // Counter-Strike 1.6
	"cs2":          730,     // Counter-Strike 2
	"cscz":         80,      // Counter-Strike: Condition Zero
	"csgo":         730,     // Counter-Strike: Global Offensive
	"css":          240,     // Counter-Strike: Source
	"ct":           1307550, // Craftopia
	"dab":          317360,  // Double Action: Boogaloo
	"dayz":         221100,  // DayZ
	"dmc":          40,      // Deathmatch Classic
	"dod":          30,      // Day of Defeat
	"dodr":         1088090, // Day of Dragons
	"dods":         300,     // Day of Defeat: Source
	"doi":          447820,  // Day of Infamy
	"dst":          322330,  // Don't Starve Together
	"dys":          17580,   // Dystopia
	"eco":          382310,  // Eco
	"em":           17740,   // Empires Mod
	"ens":          1203620, // Enshrouded
	"ets2":         227300,  // Euro Truck Simulator 2
	"factorio":     427520,  // Factorio
	"fdry":         983870,  // FOUNDRY
	"fivem":        271590,  // FiveM (GTA V)
	"fof":          265630,  // Fistful of Frags
	"gb":           16900,   // Ground Branch
	"gmod":         4000,    // Garry's Mod
	"hcu":          523660,  // HYPERCHARGE: Unboxed
	"hl2dm":        320,     // Half-Life 2: Deathmatch
	"hldm":         70,      // Half-Life: Deathmatch
	"hldms":        360,     // Half-Life Deathmatch: Source
	"hw":           393420,  // Hurtworld
	"hz":           1766060, // HumanitZ
	"icarus":       1149460, // Icarus
	"ins":          222880,  // Insurgency
	"inss":         581320,  // Insurgency: Sandstorm
	"ios":          673560,  // IOSoccer
	"jbep3":        869480,  // Jabroni Brawl: Episode 3
	"jc2":          259080,  // Just Cause 2 Multiplayer
	"jc3":          619910,  // Just Cause 3 Multiplayer
	"kf":           1250,    // Killing Floor
	"kf2":          232090,  // Killing Floor 2
	"l4d":          500,     // Left 4 Dead
	"l4d2":         550,     // Left 4 Dead 2
	"ls22":         1248130, // Landwirtschafts-Simulator 22
	"ls25":         2300320, // Landwirtschafts-Simulator 25
	"mcv":          1012110, // Military Conflict: Vietnam
	"mgh":          915810,  // Midnight Ghost Hunt
	"mh":           629760,  // MORDHAU
	"moe":          1371580, // Myth of Empires
	"moria":        2933130, // Der Herr der Ringe: Return to Moria
	"mta":          12120,   // Multi Theft Auto (GTA San Andreas)
	"nd":           17710,   // Nuclear Dawn
	"nec":          1169040, // Necesse
	"nera":         2686630, // Voyagers of Nera
	"nightingale":  1928980, // Nightingale
	"nll":          1873120, // No Love Lost
	"nmrih":        224260,  // No More Room in Hell
	"nos":          1963370, // No One Survived
	"notd":         1377380, // Night of the Dead
	"ns2":          4920,    // Natural Selection 2
	"ns2c":         310110,  // NS2: Combat
	"ohd":          736590,  // Operation: Harsh Doorstop
	"openmp":       12120,   // open.mp (GTA San Andreas, SA-MP)
	"opfor":        50,      // Half-Life: Opposing Force
	"palworld":     1623730, // Palworld
	"pc":           234630,  // Project Cars
	"pc2":          378860,  // Project Cars 2
	"pvkii":        17570,   // Pirates, Vikings & Knights II
	"pvr":          555160,  // Pavlov VR
	"ql":           282440,  // Quake Live
	"redm":         1174180, // RedM (Red Dead Redemption 2)
	"ricochet":     60,      // Ricochet
	"ro":           1200,    // Red Orchestra: Ostfront 41-45
	"romestead":    1805320, // Romestead
	"rsdw":         1374490, // RuneScape: Dragonwilds
	"rust":         252490,  // Rust
	"rw":           324080,  // Rising World
	"rwr":          270150,  // Running With Rifles
	"satisfactory": 526870,  // Satisfactory
	"sb":           211820,  // Starbound
	"sbots":        889400,  // StickyBots
	"scpsl":        700330,  // SCP: Secret Laboratory
	"scum":         513710,  // SCUM
	"sm":           2646460, // Soulmask
	"smalland":     768200,  // Smalland: Survive the Wilds
	"snm":          810040,  // Swords 'n Magic and Stuff
	"sol":          638490,  // Soldat
	"sotf":         1326470, // Sons of the Forest
	"squad":        393380,  // Squad
	"squad44":      736220,  // Squad 44
	"srup":         1631270, // StarRupture
	"st":           544550,  // Stationeers
	"stn":          541300,  // Survive the Nights
	"sunkenland":   2080690, // Sunkenland
	"sven":         225840,  // Sven Co-op
	"sw":           573090,  // Stormworks: Build and Rescue
	"terraria":     105600,  // Terraria
	"tf2":          440,     // Team Fortress 2
	"tf2c":         3545060, // Team Fortress 2 Classified
	"tfc":          20,      // Team Fortress Classic
	"tforest":      242760,  // The Forest
	"tfront":       2285150, // The Front
	"ti":           376210,  // The Isle
	"tmnf":         11020,   // Trackmania Nations Forever
	"tmodloader":   1281930, // tModLoader (Terraria mit Mods)
	"trackmania":   2225070, // Trackmania (2020)
	"ttw":          2313330, // TerraTech Worlds
	"tu":           394690,  // Tower Unite
	"tw":           380840,  // Teeworlds
	"unt":          304930,  // Unturned
	"valheim":      892970,  // Valheim
	"vein":         1857950, // VEIN
	"vr":           1604030, // V Rising
	"vs":           3043210, // Vampire Slayer
	"wf":           671610,  // Warfork
	"wf2":          1203190, // Wreckfest 2
	"windrose":     3041230, // Windrose
	"wurm":         366220,  // Wurm Unlimited
	"zomboid":      108600,  // Project Zomboid
	"zps":          17500,   // Zombie Panic! Source
}

// StoreApp returns the App-ID of the game in the Steam shop, or 0 for a game
// that is not sold there.
func (t Template) StoreApp() int {
	if t.ID != "" && t.ID == catalogID(t.AppID) {
		return t.AppID
	}
	return storeApps[t.ID]
}

// Games without a template, whose server has the App-ID of the game itself.
var catalogPictures = []int{1058020, 2210, 6020, 6030}

func catalogID(app int) string { return "app-" + strconv.Itoa(app) }

// Pictured returns what is needed to show a picture: a template, or a game that
// is only in the list of known servers.
func Pictured(id string) (Template, bool) {
	for _, app := range catalogPictures {
		if id == catalogID(app) {
			return Template{ID: id, AppID: app, Name: "App-ID " + strconv.Itoa(app)}, true
		}
	}
	return ByID(id)
}

// Picture returns the game of an entry for its picture.
func (e Entry) Picture() Template {
	t, ok := Pictured(catalogID(e.AppID))
	if !ok {
		t = Template{}
	}
	t.Name = e.Name
	return t
}

// sitePictures are pictures from the maker, for games that Steam does not sell:
// one with the logo and one for wide places.
var sitePictures = map[string][2]string{
	"minecraft": minecraftPictures, "paper": minecraftPictures, "bedrock": minecraftPictures,
	"ts3": teamSpeakPictures, "ts6": teamSpeakPictures,
	"titans": {pressTitans + "PathofTitans_Logo_1920x1080.jpg", pressTitans + "PathofTitans_AllosaurusEatsStyracosaurus_1920x1080.jpg"},
	// Only a logo, the wide picture is behind it.
	"vintage": {"https://media.vintagestory.at/monthly_2018_02/gamelogo-vintagestory-banner.png.05569bcb37e8009e6c751d354a4dd033.png", modDB + "games/1/55/54959/2018-03-22_09-23-08.jpg"},
	"hytale":  {"https://upload.wikimedia.org/wikipedia/en/b/ba/Hytale_logo.png", modDB + "games/1/70/69225/12.jpg"},
	// Pictures from the game. The name is written on them.
	"bf1942": same("games/1/1/41/profile1.jpg"), "bfv": same("games/1/1/77/battlefield-vietnam-c.jpg"), "bf2": same("games/1/1/109/Battlefield_2_PC_Image_3.jpg"),
	"luanti": same("games/1/16/15076/20110618_farmesh5-480x360.png"),
	"ahl":    same("mods/1/14/13391/d.jpg"), "ts": same("mods/1/1/144/22763.jpg"), "ns": same("mods/1/1/47/22757.jpg"),
	"bb": same("mods/1/5/4064/brainbread_heaven_gate3.jpg"), "sfc": same("mods/1/5/4747/51344.jpg"), "zmr": same("mods/1/34/33795/kink_1.png"),
}

const (
	modDB       = "https://media.moddb.com/images/"
	pressTitans = "https://presskit.alderongames.com/path-of-titans/images/Wallpapers%20-%20Horizontal/"
)

func same(p string) [2]string { return [2]string{modDB + p, modDB + p} }

// PictureKind is "logo" if the picture is only a logo, "plain" if the name is
// not on it, and empty for all others.
func (t Template) PictureKind() string {
	switch p := sitePictures[t.ID]; {
	case t.ID == "vintage" || t.ID == "hytale":
		return "logo"
	case p[0] == p[1] && strings.HasPrefix(p[0], modDB):
		return "plain"
	}
	return ""
}

var minecraftPictures = [2]string{
	"https://www.minecraft.net/content/dam/minecraftnet/games/minecraft/key-art/About-Minecraft_Featured-Image-0_570x321.jpg",
	"https://www.minecraft.net/content/dam/minecraftnet/games/minecraft/key-art/Minecraft%20_Holiday_Game_Drop_2025_OV-PMP_1280x720.jpg",
}

var teamSpeakPictures = [2]string{
	"https://www.teamspeak.com/user/themes/teamspeak/images/ts-share-image2.jpg",
	"https://www.teamspeak.com/user/themes/teamspeak/images/ts-share-image2.jpg",
}

// SitePictures returns the addresses of the picture with the logo and of the
// wide one, or empty strings.
func (t Template) SitePictures() (card, hero string) {
	p := sitePictures[t.ID]
	return p[0], p[1]
}
