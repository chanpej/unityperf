package services

import "testing"

func TestWindowThemeIsRemembered(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	light, lightTheme := WindowStyle()
	for _, dark := range []bool{true, true, false, false} {
		if err := saveWindowTheme(dark); err != nil {
			t.Fatal(err)
		}
		colour, theme := WindowStyle()
		if (colour != light) != dark || (theme != lightTheme) != dark {
			t.Fatalf("dark=%v: %v %v", dark, colour, theme)
		}
	}
}
