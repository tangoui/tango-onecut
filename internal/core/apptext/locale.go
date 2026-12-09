package apptext

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/tangoui/tango/i18n"
)

const (
	System  = "system"
	Chinese = "zh-CN"
	English = "en"
)

//go:embed locales/*.json
var catalogs embed.FS

var loadCatalogs = sync.OnceValue(func() error { return i18n.Load(catalogs, "locales") })
var enabled atomic.Bool

// Use applies the preference and enables translations for the desktop UI.
func Use(choice string) error {
	if !validChoice(choice) {
		return fmt.Errorf("unknown language preference %q", choice)
	}
	if err := loadCatalogs(); err != nil {
		return err
	}
	if choice == System {
		choice = ""
		i18n.Refresh()
	}
	i18n.SetLocale(choice)
	enabled.Store(true)
	return nil
}

func validChoice(s string) bool { return s == System || s == Chinese || s == English }

func IsEnglish() bool { return enabled.Load() && i18n.Locale() == English }

func ReadPreference(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return System, nil
	}
	if err != nil {
		return System, err
	}
	if choice := strings.TrimSpace(string(data)); validChoice(choice) {
		return choice, nil
	}
	return System, nil
}

func SavePreference(path, choice string) error {
	if !validChoice(choice) {
		return fmt.Errorf("unknown language preference %q", choice)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".language-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintln(f, choice)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Text translates application-authored labels. Resource names and edited text
// bypass it so they retain the exact spelling chosen by the user.
func Text(source string) string {
	if IsEnglish() && strings.ContainsFunc(source, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return i18n.T(source)
	}
	return source
}

func Error(message string) error { return &localizedError{format: message} }

func Errorf(format string, args ...any) error {
	return &localizedError{format: format, args: args, cause: errors.Unwrap(fmt.Errorf(format, args...))}
}

type localizedError struct {
	format string
	args   []any
	cause  error
}

func (e *localizedError) Error() string {
	if len(e.args) == 0 {
		return Text(e.format)
	}
	return fmt.Errorf(Text(e.format), e.args...).Error()
}
func (e *localizedError) Unwrap() error { return e.cause }
