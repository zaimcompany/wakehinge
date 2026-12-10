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

type desktopLanguage string

const (
	desktopEnglish desktopLanguage = "en"
	desktopTurkish desktopLanguage = "tr"
)

func (l desktopLanguage) text(english, turkish string) string {
	if l == desktopTurkish {
		return turkish
	}
	return english
}

type desktopClient struct {
	language desktopLanguage
}

type desktopIntegration struct {
	URL   string            `json:"url"`
	Token string            `json:"token"`
	Tools []connectors.Tool `json:"tools"`
}

func (c desktopClient) Status() (power.Status, error) {
	var status power.Status
	err := c.request("GET", "/api/status", nil, &status)
	return status, err
}

func (c desktopClient) Control(action map[string]any) (power.Status, error) {
	var status power.Status
	err := c.request("POST", "/api/control", action, &status)
	return status, err
}

func (c desktopClient) Integration(showToken bool) (desktopIntegration, error) {
	var result desktopIntegration
	path := "/api/integration"
	if showToken {
		path += "?token=1"
	}
	err := c.request("GET", path, nil, &result)
	return result, err
}

func (c desktopClient) Connect(id string, disconnect bool) (string, error) {
	var result struct {
		Message string `json:"message"`
	}
	err := c.request("POST", "/api/connect", map[string]any{"tool": id, "disconnect": disconnect}, &result)
	return result.Message, err
}

func (c desktopClient) Quit() error {
	return c.request("POST", "/api/quit", nil, nil)
}

func (c desktopClient) Update(method, path string) (*update.Status, error) {
	var result update.Status
	if err := c.request(method, path, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c desktopClient) request(method, path string, input, output any) error {
	dir, err := dataDir()
	if err != nil {
		return errors.New(c.language.text("Could not locate the settings folder.", "Kullanıcı ayar dizini bulunamadı."))
	}
	var current session
	if err := readJSON(filepath.Join(dir, "session.json"), &current); err != nil || !isCurrentPeer(current.Token) {
		return errors.New(c.language.text("Could not connect to the WakeHinge background service.", "WakeHinge arka plan hizmetine bağlanılamadı."))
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
	if c.language != "" {
		req.Header.Set("Accept-Language", string(c.language))
	}
	req.Header.Set("X-WakeHinge-Panel", current.PanelKey)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New(c.language.text("The background service did not respond. Try again.", "Arka plan hizmetinden yanıt alınamadı. Yeniden deneyin."))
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
		return errors.New(c.language.text("WakeHinge could not complete the request.", "WakeHinge isteği tamamlanamadı."))
	}
	if output != nil {
		if err := decoder.Decode(output); err != nil {
			return errors.New(c.language.text("The background service returned an unreadable response.", "Arka plan hizmetinden gelen yanıt okunamadı."))
		}
	}
	return nil
}
