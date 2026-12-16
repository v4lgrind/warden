package main

import "testing"

func TestIDFrom(t *testing.T) {
	for in, want := range map[string]int{"": 1000, "1001": 1001, "0": 0} {
		env := []string{}
		if in != "" {
			env = append(env, "WARDEN_DATA_UID="+in)
		}
		if got, err := idFrom(env, "WARDEN_DATA_UID"); err != nil || got != want {
			t.Errorf("%q: got %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"abc", "-1", "1e3"} {
		if _, err := idFrom([]string{"WARDEN_DATA_UID=" + in}, "WARDEN_DATA_UID"); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}
