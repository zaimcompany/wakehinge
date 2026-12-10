package panel

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

// Clients predating the language selector receive their original Turkish responses.
func responseLanguage(header string) string {
	language, best := "tr", 0.0
	for _, entry := range strings.Split(strings.ToLower(header), ",") {
		tag, param, hasParam := strings.Cut(strings.TrimSpace(entry), ";")
		tag, _, _ = strings.Cut(strings.TrimSpace(tag), "-")
		if tag != "en" && tag != "tr" {
			continue
		}
		weight := 1.0
		if hasParam {
			value, ok := strings.CutPrefix(strings.TrimSpace(param), "q=")
			q, err := strconv.ParseFloat(value, 64)
			if !ok || err != nil || q < 0 || q > 1 {
				continue
			}
			weight = q
		}
		if weight > best {
			language, best = tag, weight
		}
	}
	return language
}

func localizedResponse(w http.ResponseWriter, value any) any {
	if w.Header().Get("Content-Language") != "en" {
		return value
	}
	switch body := value.(type) {
	case power.Status:
		body.Error = englishMessage(body.Error)
		body.LidProtectionError = englishMessage(body.LidProtectionError)
		body.Capabilities.IdleSleep = englishMessage(body.Capabilities.IdleSleep)
		body.Capabilities.LidSleep = englishMessage(body.Capabilities.LidSleep)
		body.Capabilities.Shutdown = englishMessage(body.Capabilities.Shutdown)
		return body
	case update.Status:
		switch body.State {
		case "available":
			body.Message = "WakeHinge " + body.Latest + " is available."
		case "downloading":
			body.Message = "Downloading and verifying WakeHinge " + body.Latest + "…"
		case "ready":
			body.Message = "WakeHinge " + body.Latest + " is verified and ready to install."
		default:
			body.Message = englishMessage(body.Message)
		}
		return body
	case map[string]string:
		for _, key := range []string{"message", "error"} {
			if message, ok := body[key]; ok {
				body[key] = englishMessage(message)
			}
		}
	}
	return value
}

// Only service-owned messages are localized. Paths, tool identifiers, OS
// diagnostics and user-supplied job names retain their original values.
func englishMessage(s string) string {
	if translated, ok := english[s]; ok {
		return translated
	}
	head, detail, nested := strings.Cut(s, ": ")
	if nested {
		switch {
		case head == power.ErrBackend.Error():
			return english[head] + ": " + englishMessage(detail)
		case strings.HasSuffix(head, " ayarları güncellenemedi"):
			return "Could not update settings for " + strings.TrimSuffix(head, " ayarları güncellenemedi") + ": " + englishMessage(detail)
		case strings.HasPrefix(head, "hooks."):
			return head + ": " + englishMessage(detail)
		}
		if prefix, ok := english[head]; ok {
			return prefix + ": " + detail
		}
	}
	if tool, ok := strings.CutPrefix(s, "Bağlantı kaldırıldı. Açık "); ok {
		if name, ok := strings.CutSuffix(tool, " oturumlarını yeniden başlatın."); ok {
			return "Disconnected. Restart any open " + name + " sessions."
		}
	}
	if name, ok := strings.CutSuffix(s, " ayarı bir liste olmalı"); ok {
		return name + " must be a list"
	}
	if name, ok := strings.CutSuffix(s, " mutlak bir dosya yolu olmalı"); ok {
		return name + " must be an absolute path"
	}
	return s
}

var english = map[string]string{
	"GitHub’a ulaşılamadı. İnternet bağlantını kontrol edip tekrar dene.":                 "Could not reach GitHub. Check your internet connection and try again.",
	"GitHub’da erişilebilir bir kararlı sürüm henüz yok.":                                 "No stable release is available on GitHub yet.",
	"GitHub isteği sınırlandırdı veya reddetti. Daha sonra tekrar dene.":                  "GitHub limited or denied the request. Try again later.",
	"GitHub sürüm denetimini tamamlayamadı. Tekrar dene.":                                 "GitHub could not complete the update check. Try again.",
	"GitHub sürüm bilgisi okunamadı.":                                                     "Could not read the GitHub release information.",
	"GitHub’da yayımlanmış kararlı sürüm bulunamadı.":                                     "No published stable release was found on GitHub.",
	"GitHub sürüm etiketi desteklenmiyor.":                                                "The GitHub release tag is unsupported.",
	"Daha yeni bir kararlı sürüm yok.":                                                    "You have the latest stable release.",
	"Bu cihaz için doğrulanabilir bir güncelleme paketi bulunamadı.":                      "No verifiable update package was found for this device.",
	"Geçersiz yerel adres.":                                                               "Invalid local address.",
	"İstek başka bir kaynaktan geldi.":                                                    "The request came from a different origin.",
	"WakeHinge uygulamasını yeniden açın.":                                                "Reopen WakeHinge.",
	"Geçersiz bağlantı anahtarı.":                                                         "Invalid connection key.",
	"Tek bir ayar gönderin.":                                                              "Send one setting at a time.",
	"30 dakika, 1 saat, 4 saat veya süresiz koruma seçin.":                                "Choose 30 minutes, 1 hour, 4 hours or indefinite protection.",
	"Ayar diske kaydedilemedi.":                                                           "Could not save the setting to disk.",
	"Geçersiz AI oturumu.":                                                                "Invalid AI session.",
	"Bu AI aracı panelden bağlı değil.":                                                   "Connect this AI tool in the panel.",
	"Geçersiz AI sinyali.":                                                                "Invalid AI signal.",
	"Geçersiz JSON isteği.":                                                               "Invalid JSON request.",
	"Claude Code’u yeniden başlatın. Bağlantıyı /hooks menüsünden kontrol edebilirsiniz.": "Restart Claude Code. Check the connection in the /hooks menu.",
	"Codex’te /hooks menüsünden veya masaüstündeki Ayarlar → Hooks bölümünden WakeHinge bağlantısına güvenin.": "In Codex, trust the WakeHinge connection in the /hooks menu or in Settings → Hooks on the desktop.",
	"Gemini CLI’ı yeniden başlatın. Bağlantıyı /hooks list ile kontrol edebilirsiniz.":                         "Restart Gemini CLI. Check the connection with /hooks list.",
	"Bilinmeyen araç": "Unknown tool",
	"Boşta uyku engellenir. Modern Standby kullanan cihazlarda Windows, pilde bu isteği süreyle sınırlayabilir.": "Idle sleep is prevented. On devices with Modern Standby, Windows may limit how long protection lasts on battery.",
	"Denetim Masası → Güç Seçenekleri → Kapak kapatıldığında yapılacakları seçin → Hiçbir şey yapma.":            "Control Panel → Power Options → Choose what closing the lid does → Do nothing.",
	"Normal kapatmada Windows görev uyarısı gösterir. Kullanıcı kapatmaya devam edebilir.":                       "During a normal shutdown, Windows warns about active work. You can still continue shutting down.",
	"Windows güç koruması penceresi kapandı":                                                                     "The Windows power protection window closed",
	"İndirilenler klasörü bulunamadı.":                                                                           "Could not find the Downloads folder.",
	"İndirilenler klasöründe WakeHinge klasörü oluşturulamadı.":                                                  "Could not create a WakeHinge folder in Downloads.",
	"WakeHinge indirme konumu geçerli bir klasör değil.":                                                         "The WakeHinge download location is not a valid folder.",
	"Güncellemenin indirme yolunda farklı türde bir dosya var.":                                                  "A different type of file already exists at the download path.",
	"Önceden indirilen paket okunamadı.":                                                                         "Could not read the previously downloaded package.",
	"İndirme konumuna erişilemedi.":                                                                              "Could not access the download location.",
	"Güncelleme indirilemedi. Bağlantını kontrol edip tekrar dene.":                                              "Could not download the update. Check your connection and try again.",
	"İndirilen paketin boyutu sürüm bilgisiyle eşleşmiyor.":                                                      "The downloaded package size does not match the release information.",
	"İndirilenler klasörüne yazılamadı.":                                                                         "Could not write to the Downloads folder.",
	"Güncelleme paketi kaydedilemedi.":                                                                           "Could not save the update package.",
	"Doğrulanan paket kaydedilemedi. Dosya açıksa kapatıp tekrar dene.":                                          "Could not save the verified package. Close the file if it is open and try again.",
	"Paket okunurken veya kaydedilirken hata oluştu. Tekrar dene.":                                               "Could not read or save the package. Try again.",
	"Güncelleme paketinin SHA-256 doğrulaması başarısız. Yeniden indir.":                                         "The package failed SHA-256 verification. Download it again.",
	"ayar dosyasının sembolik bağlantısı çözülmedi":                                                              "could not resolve the settings file symlink",
	"ayar yolu normal bir dosya olmalı":                                                                          "the settings path must be a regular file",
	"ayar dosyası geçerli bir JSON nesnesi olmalı":                                                               "the settings file must contain a valid JSON object",
	"hooks ayarı bir JSON nesnesi olmalı":                                                                        "the hooks setting must be a JSON object",
	"hook grubu bir JSON nesnesi olmalı":                                                                         "the hook group must be a JSON object",
	"hook grubunun hooks alanı bir liste olmalı":                                                                 "the hooks field in the hook group must be a list",
	"ayar dosyası başka bir program tarafından değiştirildi. Tekrar deneyin":                                     "another program changed the settings file. Try again",
	"Önce panelden korumayı açın.":                                                                               "Turn on protection in the panel first.",
	"AI sinyallerine panelden izin verin.":                                                                       "Allow local AI signals in the panel.",
	"İşin süresi dolmuş veya koruma kapatılmış.":                                                                 "The job expired or protection was turned off.",
	"İş adı 1–100 karakter olmalı ve kontrol karakteri içermemeli.":                                              "Use a job name of 1–100 characters without control characters.",
	"En fazla 128 iş aynı anda çalışabilir.":                                                                     "Up to 128 jobs can run at the same time.",
	"Sistem koruması başlatılamadı":                                                                              "Could not start system sleep protection",
	"Bu cihazda uygulamadan kapak koruması ayarlanamıyor.":                                                       "WakeHinge cannot configure closed-lid protection on this device.",
	"Sistem koruması beklenmedik şekilde sona erdi.":                                                             "System sleep protection ended unexpectedly.",
	"WakeHinge güncelleme için yeniden başlatılıyor.":                                                            "WakeHinge is restarting for an update.",
	"Güncelleme paketi değişti. Güncellemeleri yeniden denetleyin.":                                              "The update package changed. Check for updates again.",
	"Güncellemek için işleri tamamlayın ve etkin korumayı ve kapak iznini kapatın.":                              "To update, finish active jobs and turn off protection and closed-lid permission.",
	"WakeHinge yeniden başlatılıyor.":                                                                            "WakeHinge is restarting.",
	"Güncellemeler henüz denetlenmedi.":                                                                          "Updates have not been checked yet.",
	"GitHub sürümleri denetleniyor…":                                                                             "Checking GitHub releases…",
	"Sürüm numarası okunamadı.":                                                                                  "Could not read the version number.",
	"Kapak koruması için çalışma dizini oluşturulamadı.":                                                         "Could not create a working folder for lid protection.",
	"Kapak koruması için yerel izin başlatılamadı.":                                                              "Could not initialize local lid permission.",
	"Kapak koruması için yönetici onayı iptal edildi.":                                                           "Administrator approval for closed-lid protection was cancelled.",
	"macOS önceki uyku ayarını doğrulayamadı. Kurtarma, bir sonraki sistem açılışında yeniden denenecek.":        "macOS could not verify the previous sleep setting. Recovery will be retried at the next startup.",
	"Kapak korumasının sistem kilidi alınamadı. Uygulamadan çıkıp tekrar açın.":                                  "Could not acquire the system lock for lid protection. Quit and reopen WakeHinge.",
	"Kapak koruması yardımcı işlemi beklenmedik şekilde durdu.":                                                  "The lid protection helper stopped unexpectedly.",
	"macOS kapak koruması yardımcı işlemini çalıştıramadı.":                                                      "macOS could not run the lid protection helper.",
	"Kapak koruması için yerel sinyal güncellenemedi.":                                                           "Could not update the local lid protection signal.",
	"Kapak koruması başlatılamadı.":                                                                              "Could not start closed-lid protection.",
	"macOS kapak korumasını uygulayamadı.":                                                                       "macOS could not apply closed-lid protection.",
	"Boşta uyku engellenir. Ekran kapanabilir.":                                                                  "Idle sleep is prevented. The screen can turn off.",
	"Kapak kapalı koruması ayrı olarak açılır ve yönetici onayı ister.":                                          "Enable closed-lid protection separately and approve the administrator prompt.",
	"macOS kapatma, yeniden başlatma ve elle uyutma komutlarını uygulayabilir.":                                  "macOS can still shut down, restart or sleep when requested manually.",
	"caffeinate başlatılamadı":                                                                                   "Could not start caffeinate",
	"macOS uyku koruması sona erdi.":                                                                             "macOS sleep protection ended.",
	"macOS uyku koruması sona erdi":                                                                              "macOS sleep protection ended",
	"macOS uyku koruması doğrulanamadı.":                                                                         "Could not verify macOS sleep protection.",
	"systemd-logind otomatik uyku ve hazırda bekletme isteklerini durdurur.":                                     "systemd-logind blocks automatic sleep and hibernation requests.",
	"Kapak olayını systemd-logind yönetiyorsa uyku engellenir. Masaüstü ortamı kapağı kendi yönetiyorsa güç ayarları da geçerlidir.":     "If systemd-logind handles the lid, closing it will not suspend the computer. If your desktop handles the lid, its power settings also apply.",
	"Sistem korumayı dikkate alan kapatma ve yeniden başlatma taleplerini durdurur. Kapatmak için panelden korumayı devre dışı bırakın.": "The system blocks shutdown and restart requests that respect inhibitors. Turn off protection in the panel to shut down.",
	"systemd-inhibit bulunamadı. Bu özellik için systemd-logind gerekli":                                                                 "Could not find systemd-inhibit. This feature requires systemd-logind",
	"systemd-inhibit başlatılamadı":                      "Could not start systemd-inhibit",
	"systemd-logind zamanında yanıt vermedi.":            "systemd-logind did not respond in time.",
	"systemd-logind korumayı başlatamadı":                "systemd-logind could not start protection",
	"systemd-inhibit korumanın başladığını doğrulamadı.": "systemd-inhibit did not confirm that protection started.",
	"systemd-inhibit beklenmedik şekilde durdu.":         "systemd-inhibit stopped unexpectedly.",
	"systemd-inhibit beklenmedik şekilde durdu":          "systemd-inhibit stopped unexpectedly",
}
