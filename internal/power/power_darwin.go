package power

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func capabilities() Capabilities {
	return Capabilities{
		IdleSleep: "Boşta uyku engellenir. Ekran kapanabilir.",
		LidSleep:  "Kapak kapalı koruması ayrı olarak açılır ve yönetici onayı ister.",
		Shutdown:  "macOS kapatma, yeniden başlatma ve elle uyutma komutlarını uygulayabilir.",
	}
}

func acquire() (func(), <-chan error, error) {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", fmt.Sprint(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("caffeinate başlatılamadı: %w", err)
	}

	done := make(chan struct{})
	lost := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if err == nil {
			lost <- fmt.Errorf("macOS uyku koruması sona erdi.")
		} else {
			lost <- fmt.Errorf("macOS uyku koruması sona erdi: %w", err)
		}
		close(done)
	}()
	release := func() {
		_ = cmd.Process.Kill()
		<-done
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	pidPrefix := fmt.Sprintf("pid %d(caffeinate):", cmd.Process.Pid)
	for {
		out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "assertions").Output()
		if err == nil {
			for line := range strings.SplitSeq(string(out), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), pidPrefix) && strings.Contains(line, " PreventUserIdleSystemSleep ") {
					return release, lost, nil
				}
			}
		}
		select {
		case err := <-lost:
			release()
			return nil, nil, err
		case <-ctx.Done():
			release()
			return nil, nil, fmt.Errorf("macOS uyku koruması doğrulanamadı.")
		case <-ticker.C:
		}
	}
}
