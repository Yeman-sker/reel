package main

import "testing"

func TestFormatTransportReadout(t *testing.T) {
	p, s := formatTransportReadout("00:03.67", 220, 360, false)
	if p != "00:03" || s != ".67" {
		t.Fatalf("timecode mode got (%q, %q), want (\"00:03\", \".67\")", p, s)
	}

	p, s = formatTransportReadout("00:03.67", 220, 360, true)
	if p != "f220" || s != " / 360" {
		t.Fatalf("frame mode got (%q, %q), want (\"f220\", \" / 360\")", p, s)
	}
}

func TestShortProjectTitle(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"Halcyon — Calm Daily Health (M2)", "Halcyon"},
		{"Reel Studio - Showreel", "Reel Studio"},
		{"Minimal", "Minimal"},
		{"", "Untitled"},
	}
	for _, tc := range cases {
		if got := shortProjectTitle(tc.in); got != tc.want {
			t.Errorf("shortProjectTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
