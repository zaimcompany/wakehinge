package power

import "testing"

func TestWindowsShutdownDecision(t *testing.T) {
	tests := []struct {
		name  string
		flags uintptr
		want  uintptr
	}{
		{name: "ordinary shutdown prompts the user", flags: 0, want: 0},
		{name: "forced shutdown proceeds", flags: 0x40000000, want: 1},
		{name: "servicing proceeds", flags: 0x00000001, want: 1},
		{name: "logoff proceeds", flags: 0x80000000, want: 1},
		{name: "combined system flags proceed", flags: 0xc0000001, want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			const queryEndSession = 0x0011
			if got := windowsWindowProc(0, queryEndSession, 0, test.flags); got != test.want {
				t.Fatalf("WM_QUERYENDSESSION flags %#x: got %d, want %d", test.flags, got, test.want)
			}
		})
	}
}
