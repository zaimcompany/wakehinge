package connectors

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

type configObject map[string]json.RawMessage

func readConfig(path string) (configObject, []byte, os.FileInfo, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, linkErr := os.Lstat(path); linkErr == nil {
			return nil, nil, nil, fmt.Errorf("ayar dosyasının sembolik bağlantısı çözülmedi: %s", path)
		}
		return make(configObject), nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, nil, fmt.Errorf("ayar yolu normal bir dosya olmalı: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, err
	}
	var config configObject
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &config); err != nil || config == nil {
		return nil, nil, nil, fmt.Errorf("ayar dosyası geçerli bir JSON nesnesi olmalı: %s", path)
	}
	return config, data, info, nil
}

func configureFile(spec specification, executable, path string, disconnect bool) (bool, error) {
	config, original, info, err := readConfig(path)
	if err != nil {
		return false, err
	}
	updated, changed, _, err := rewriteHooks(config, spec, executable, disconnect)
	if err != nil || !changed {
		return false, err
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return false, err
	}
	mode := os.FileMode(0o600)
	if info != nil {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return false, err
		}
		mode = info.Mode().Perm()
	}
	err = replaceConfig(path, mode, append(data, '\n'), original)
	return err == nil, err
}

func rewriteHooks(config configObject, spec specification, executable string, disconnect bool) (configObject, bool, bool, error) {
	hooks := make(configObject)
	if data, present := config["hooks"]; present {
		if err := json.Unmarshal(data, &hooks); err != nil || hooks == nil {
			return nil, false, false, errors.New("hooks ayarı bir JSON nesnesi olmalı")
		}
	}
	changed := false
	fullyInstalled := len(spec.events) > 0
	for _, event := range spec.events {
		var groups []json.RawMessage
		if data, present := hooks[event.name]; present {
			if err := json.Unmarshal(data, &groups); err != nil || groups == nil {
				return nil, false, false, fmt.Errorf("hooks.%s ayarı bir liste olmalı", event.name)
			}
		}
		updated, edited, found, err := editEvent(groups, spec, event, executable, disconnect)
		if err != nil {
			return nil, false, false, fmt.Errorf("hooks.%s: %w", event.name, err)
		}
		fullyInstalled = fullyInstalled && found
		if !edited {
			continue
		}
		changed = true
		if len(updated) == 0 {
			delete(hooks, event.name)
		} else {
			hooks[event.name], _ = json.Marshal(updated)
		}
	}
	if changed {
		config["hooks"], _ = json.Marshal(hooks)
	}
	return config, changed, fullyInstalled, nil
}

func editEvent(groups []json.RawMessage, spec specification, event hookEvent, executable string, disconnect bool) ([]json.RawMessage, bool, bool, error) {
	desired := spec.command(executable, event, "WakeHinge")
	var expected any
	_ = json.Unmarshal(desired, &expected)
	updated := make([]json.RawMessage, 0, len(groups)+1)
	changed, foundCurrent := false, false
	for _, rawGroup := range groups {
		var group configObject
		var handlers []json.RawMessage
		if err := json.Unmarshal(rawGroup, &group); err != nil || group == nil {
			return nil, false, false, errors.New("hook grubu bir JSON nesnesi olmalı")
		}
		if err := json.Unmarshal(group["hooks"], &handlers); err != nil || handlers == nil {
			return nil, false, false, errors.New("hook grubunun hooks alanı bir liste olmalı")
		}
		remaining := make([]json.RawMessage, 0, len(handlers))
		for _, handler := range handlers {
			var actual any
			_ = json.Unmarshal(handler, &actual)
			if reflect.DeepEqual(actual, expected) {
				duplicate := foundCurrent
				foundCurrent = true
				if disconnect || duplicate {
					continue
				}
			} else if previous := spec.previousExecutable(event, handler); filepath.IsAbs(previous) {
				// Recognize a hook from an earlier executable location only when every
				// field still matches a generated hook for this exact event.
				matches := func(brand string) bool {
					var earlier any
					_ = json.Unmarshal(spec.command(previous, event, brand), &earlier)
					return reflect.DeepEqual(actual, earlier)
				}
				if matches("WakeHinge") || matches("Open Book") {
					continue
				}
			}
			remaining = append(remaining, handler)
		}
		if len(remaining) == len(handlers) {
			updated = append(updated, rawGroup)
		} else {
			changed = true
			if len(remaining) > 0 || len(group) > 1 {
				group["hooks"], _ = json.Marshal(remaining)
				groupData, _ := json.Marshal(group)
				updated = append(updated, groupData)
			}
		}
	}
	if !disconnect && !foundCurrent {
		group, _ := json.Marshal(map[string][]json.RawMessage{"hooks": {desired}})
		updated = append(updated, group)
		changed = true
	}
	return updated, changed, foundCurrent, nil
}

func replaceConfig(path string, mode os.FileMode, data, original []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(directory, ".wakehinge-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	// Avoid replacing settings changed by the running AI client while preparing our edit.
	_, current, _, err := readConfig(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("ayar dosyası başka bir program tarafından değiştirildi. Tekrar deneyin")
	}
	return os.Rename(temp.Name(), path)
}
