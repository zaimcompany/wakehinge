package power

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

func capabilities() Capabilities {
	return Capabilities{
		IdleSleep: "systemd-logind otomatik uyku ve hazırda bekletme isteklerini durdurur.",
		LidSleep:  "Kapak olayını systemd-logind yönetiyorsa uyku engellenir. Masaüstü ortamı kapağı kendi yönetiyorsa güç ayarları da geçerlidir.",
		Shutdown:  "Sistem korumayı dikkate alan kapatma ve yeniden başlatma taleplerini durdurur. Kapatmak için panelden korumayı devre dışı bırakın.",
	}
}

func acquire() (func(), <-chan error, error) {
	const readyMessage = "ready\n"
	const holdUntilEOF = `printf 'ready\n' || exit 1; IFS= read -r hold || :`

	// systemd-inhibit runs the shell only after acquiring the lock. On exit,
	// even if the main app crashes, the stdin pipe closes and the shell exits.
	cmd := exec.Command("systemd-inhibit", "--what=idle:sleep:shutdown:handle-lid-switch", "--mode=block",
		"--who=WakeHinge", "--why=An AI job is running or keep-awake is active", "--", "/bin/sh", "-c", holdUntilEOF)
	if cmd.Err != nil {
		return nil, nil, fmt.Errorf("systemd-inhibit bulunamadı. Bu özellik için systemd-logind gerekli: %w", cmd.Err)
	}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	readyRead, readyWrite, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	defer readyRead.Close()
	defer readyWrite.Close()
	if err := readyRead.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, nil, err
	}
	cmd.Stdout = readyWrite
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, nil, fmt.Errorf("systemd-inhibit başlatılamadı: %w", err)
	}
	_ = readyWrite.Close()

	var response [len(readyMessage)]byte
	_, err = io.ReadFull(readyRead, response[:])
	if err != nil || string(response[:]) != readyMessage {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, nil, errors.New("systemd-logind zamanında yanıt vermedi.")
		}
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return nil, nil, fmt.Errorf("systemd-logind korumayı başlatamadı: %s", detail)
		}
		return nil, nil, errors.New("systemd-inhibit korumanın başladığını doğrulamadı.")
	}

	stopping := make(chan struct{})
	done := make(chan struct{})
	lost := make(chan error, 1)
	go func() {
		defer close(done)
		err := cmd.Wait()
		select {
		case <-stopping:
			return
		default:
		}
		if err == nil {
			lost <- errors.New("systemd-inhibit beklenmedik şekilde durdu.")
			return
		}
		lost <- fmt.Errorf("systemd-inhibit beklenmedik şekilde durdu: %w", err)
	}()

	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			close(stopping)
			_ = stdin.Close()
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			select {
			case <-done:
			case <-timer.C:
				_ = cmd.Process.Kill()
				<-done
			}
		})
	}
	return release, lost, nil
}
