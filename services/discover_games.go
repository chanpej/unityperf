package services

import (
	"cmp"
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/unityprofiler"
)

// DeviceGames lists what one ADB device could be profiled for.
type DeviceGames struct {
	Serial string `json:"serial"`
	// Packages are running Unity development builds, found by their sockets.
	Packages []string `json:"packages"`
	// Foreground is set instead when the phone does not let ADB list sockets.
	// It is only a guess: the app may not be a Unity development build.
	Foreground string `json:"foreground"`
}

// LANGame is a Player that announced itself on the local network.
type LANGame struct {
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Name   string `json:"name"`
	Device string `json:"device"`
}

// DiscoverDeviceGames looks for running Unity development builds over ADB.
func (p *PerfService) DiscoverDeviceGames() ([]DeviceGames, error) {
	p.mu.Lock()
	run := p.adbRun
	p.mu.Unlock()
	devices, err := adbforward.ListDevices(run)
	if err != nil {
		return nil, err
	}
	result := make([]DeviceGames, len(devices))
	var group sync.WaitGroup
	for i, device := range devices {
		group.Go(func() { result[i] = deviceGames(run, device.Serial) })
	}
	group.Wait()
	return result, nil
}

func deviceGames(run adbforward.Runner, serial string) DeviceGames {
	games := DeviceGames{Serial: serial, Packages: []string{}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := run(ctx, "-s", serial, "shell", "cat /proc/net/unix 2>/dev/null")
	if err != nil || strings.TrimSpace(out) == "" {
		if ctx.Err() == nil {
			games.Foreground = adbforward.ForegroundPackage(run, serial)
		}
		return games
	}
	for _, name := range adbforward.ParseUnityAbstractSockets(out) {
		if name = adbforward.NormalizePackageID(name); adbforward.ValidatePackageID(name) == nil {
			games.Packages = append(games.Packages, name)
		}
	}
	slices.Sort(games.Packages)
	return games
}

// DiscoverLANGames listens for Player announcements, which arrive about once a
// second. Routers that filter multicast hide them.
func (p *PerfService) DiscoverLANGames() ([]LANGame, error) {
	players, err := unityprofiler.Discover(context.Background(), 2200*time.Millisecond)
	return lanGames(players), err
}

func lanGames(players []unityprofiler.PlayerInfo) []LANGame {
	games := []LANGame{}
	for _, player := range players {
		ip := net.ParseIP(player.IP)
		// Development builds running on this PC announce themselves from loopback.
		if !player.SupportsProfile() || ip == nil || !(ip.IsGlobalUnicast() || ip.IsLoopback()) || player.Port < 1 || player.Port > 65535 {
			continue
		}
		games = append(games, LANGame{Host: player.IP, Port: player.Port, Name: player.ProjectName, Device: playerDevice(player.ID)})
	}
	slices.SortFunc(games, func(a, b LANGame) int {
		return cmp.Or(cmp.Compare(a.Host, b.Host), cmp.Compare(a.Port, b.Port))
	})
	return games
}

// playerDevice reads the device from IDs such as "AndroidPlayer(Pixel):56000"
// and "AndroidPlayer(2,OPPO_PCGM00@192.168.1.23)".
func playerDevice(id string) string {
	kind, rest, ok := strings.Cut(id, "(")
	if !ok {
		return id
	}
	name, _, _ := strings.Cut(rest, ")")
	name, _, _ = strings.Cut(name, "@")
	if _, after, found := strings.Cut(name, ","); found {
		name = after
	}
	if name = strings.TrimSpace(strings.ReplaceAll(name, "_", " ")); name == "" {
		return kind
	}
	return name
}
