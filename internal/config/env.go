package config

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// leaf is one settable configuration value, addressed by its yaml path.
type leaf struct {
	path []string
	set  func(string) error
}

func (l leaf) dotted() string  { return strings.Join(l.path, ".") }
func (l leaf) envName() string { return envNameOf(l.dotted()) }

// envNameOf maps a dotted path ("ports.min") to its variable ("WARDEN_PORTS_MIN").
func envNameOf(dotted string) string {
	return "WARDEN_" + strings.ToUpper(strings.ReplaceAll(dotted, ".", "_"))
}

// applyEnv overrides cfg from WARDEN_* variables naming a known leaf and
// returns the dotted paths it overrode. Unknown variables are ignored.
func applyEnv(cfg *Config, environ []string) (map[string]bool, error) {
	byName := map[string]leaf{}
	for _, l := range leaves(cfg) {
		byName[l.envName()] = l
	}
	locked := map[string]bool{}
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		l, known := byName[name]
		if !ok || !known {
			continue
		}
		if err := l.set(value); err != nil {
			return nil, &ValidationError{Path: l.dotted(), Code: "env.invalid_value", Env: l.envName()}
		}
		locked[l.dotted()] = true
	}
	return locked, nil
}

var durationType = reflect.TypeFor[time.Duration]()

func leaves(cfg *Config) []leaf {
	var out []leaf
	var walk func(v reflect.Value, prefix []string)
	walk = func(v reflect.Value, prefix []string) {
		t := v.Type()
		for i := range t.NumField() {
			tag, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
			path := append(slices.Clone(prefix), tag)
			fv := v.Field(i)
			switch {
			case fv.Kind() == reflect.Struct:
				walk(fv, path)
			case fv.Kind() == reflect.Slice:
				// Lists (notification destinations) are set in the file only.
			case fv.Kind() == reflect.Map:
				for _, key := range ServerTypes {
					out = append(out, leaf{append(slices.Clone(path), key), mapIntSetter(fv, key)})
				}
			default:
				out = append(out, leaf{path, fieldSetter(fv)})
			}
		}
	}
	walk(reflect.ValueOf(cfg).Elem(), nil)
	return out
}

func mapIntSetter(m reflect.Value, key string) func(string) error {
	return func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		m.SetMapIndex(reflect.ValueOf(key), reflect.ValueOf(n))
		return nil
	}
}

func fieldSetter(f reflect.Value) func(string) error {
	return func(s string) error {
		switch {
		case f.Type() == durationType:
			d, err := time.ParseDuration(s)
			if err != nil {
				return err
			}
			f.SetInt(int64(d))
		case f.Kind() == reflect.String:
			f.SetString(s)
		case f.Kind() == reflect.Int:
			n, err := strconv.Atoi(s)
			if err != nil {
				return err
			}
			f.SetInt(int64(n))
		case f.Kind() == reflect.Bool:
			b, err := strconv.ParseBool(s)
			if err != nil {
				return err
			}
			f.SetBool(b)
		}
		return nil
	}
}
