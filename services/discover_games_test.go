package services

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"unityperf/internal/unityprofiler"
)

func TestDiscoverDeviceGames(t *testing.T) {
	p := newTestService()
	p.adbRun = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "devices" {
			return "List of devices attached\nA device\nB device\nC device\nD offline", nil
		}
		switch command := strings.Join(args[2:], " "); {
		case args[1] == "A" && strings.Contains(command, "/proc/net/unix"):
			return "0: 2 0 0 1 1 9 @Unity-com.b.game\n0: 2 0 0 1 1 8 @Unity-com.a.game\n0: 2 0 0 1 1 8 @Unity-bad name", nil
		case args[1] == "B" && strings.Contains(command, "/proc/net/unix"):
			return "0: 2 0 0 1 1 9 @something", nil
		case args[1] == "C" && strings.Contains(command, "/proc/net/unix"):
			return "", errors.New("permission denied")
		case args[1] == "C" && strings.Contains(command, "dumpsys"):
			return "topResumedActivity=ActivityRecord{1 u0 com.front.app/.Main t1}", nil
		}
		t.Errorf("unexpected command %v", args)
		return "", errors.New("unexpected")
	}
	got, err := p.DiscoverDeviceGames()
	want := []DeviceGames{{"A", []string{"com.a.game", "com.b.game"}, ""}, {"B", []string{}, ""}, {"C", []string{}, "com.front.app"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestLANGamesKeepConnectablePlayers(t *testing.T) {
	const profile = unityprofiler.FlagSupportsProfile
	got := lanGames([]unityprofiler.PlayerInfo{
		{IP: "192.168.1.40", Port: 55001, Flags: profile, ID: "AndroidPlayer(2,OPPO_PCGM00@192.168.1.40)", ProjectName: "Game"},
		{IP: "192.168.1.23", Port: 55000, Flags: profile, ID: "AndroidPlayer(Pixel):56000"},
		{IP: "192.168.1.9", Port: 55000, ID: "release build"},
		{IP: "127.0.0.1", Port: 55003, Flags: profile, ID: "WindowsPlayer(1,PC)", ProjectName: "Desktop"},
		{IP: "bad", Port: 55000, Flags: profile},
		{IP: "192.168.1.9", Port: 70000, Flags: profile},
	})
	want := []LANGame{{"127.0.0.1", 55003, "Desktop", "PC"}, {"192.168.1.23", 55000, "", "Pixel"}, {"192.168.1.40", 55001, "Game", "OPPO PCGM00"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}
