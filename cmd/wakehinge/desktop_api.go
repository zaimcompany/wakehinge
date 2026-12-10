package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"

	"github.com/zaimcompany/wakehinge/internal/connectors"
	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

type desktopClient struct{}

type desktopIntegration struct {
	URL   string            `json:"url"`
	Token string            `json:"token"`
	Tools []connectors.Tool `json:"tools"`
}

func (desktopClient) Status() (power.Status, error) {
	var status power.Status
	err := desktopRequest("GET", "/api/status", nil, &status)
	return status, err
}

func (desktopClient) Control(action map[string]any) (power.Status, error) {
	var status power.Status
	err := desktopRequest("POST", "/api/control", action, &status)
	return status, err
}

func (desktopClient) Integration(showToken bool) (desktopIntegration, error) {
	var result desktopIntegration
	path := "/api/integration"
	if showToken {
		path += "?token=1"
	}
	err := desktopRequest("GET", path, nil, &result)
	return result, err
}

func (desktopClient) Connect(id string, disconnect bool) (string, error) {
	var result struct {
		Message string `json:"message"`
	}
	err := desktopRequest("POST", "/api/connect", map[string]any{"tool": id, "disconnect": disconnect}, &result)
	return result.Message, err
}

func (desktopClient) Quit() error {
	return desktopRequest("POST", "/api/quit", nil, nil)
}

func (desktopClient) Update(method, path string) (*update.Status, error) {
	var result update.Status
	if err := desktopRequest(method, path, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func desktopRequest(method, path string, input, output any) error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	var current session
	if err := readJSON(filepath.Join(dir, "session.json"), &current); err != nil || !isCurrentPeer(current.Token) {
		return errors.New("WakeHinge arka plan hizmetine bağlanılamadı.")
	}
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, origin+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-WakeHinge-Panel", current.PanelKey)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if decoder.Decode(&failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return errors.New("WakeHinge isteği tamamlanamadı.")
	}
	if output != nil {
		return decoder.Decode(output)
	}
	return nil
}
