<p align="center"><img src="assets/brand/wakehinge.png" width="104" height="104" alt="WakeHinge uygulama simgesi"></p>

# WakeHinge

[English](README.md) · [Türkçe](README.tr.md)

Bilgisayarının başından kalktığında da yapay zekâ görevlerin çalışmaya devam etsin. WakeHinge, macOS, Windows ve Linux için ücretsiz, açık kaynaklı bir masaüstü uygulamasıdır. Koruma süresini kendin seçebilir veya kullandığın aracı bağlayarak iş başladığında bilgisayarı uyanık tutmasını sağlayabilirsin.

**[GitHub sürümleri](https://github.com/zaimcompany/wakehinge/releases)** · [Web sitesi](https://zaimcompany.github.io/wakehinge/tr/) · [MIT lisansı](LICENSE)

## Kurulum

Kararlı bir sürüm yayımlandığında kurulum paketleri **Releases** sayfasında görünür. Sürümü aç ve **Assets** bölümünde dosya adının sonuna bakarak bilgisayarına uygun paketi seç.

| Sistem | İndirilecek dosya | Nasıl açılır? |
| --- | --- | --- |
| macOS 13 ve üzeri | Apple çipli Mac için `macos-arm64.zip`, Intel için `macos-amd64.zip` | ZIP’i aç, **WakeHinge.app** dosyasını Uygulamalar klasörüne taşı ve çift tıkla. |
| Windows | Intel veya AMD için `windows-amd64.zip`, Arm için `windows-arm64.zip` | ZIP’i kullanmak istediğin klasöre çıkar, **WakeHinge.exe** dosyasına çift tıkla. |
| systemd kullanan Debian veya Ubuntu | `_amd64.deb` veya `_arm64.deb` | Paketi yazılım yükleyicisiyle aç. Uygulamalar menüsünden **WakeHinge**’i başlat. |
| systemd kullanan diğer Linux masaüstleri | `linux-amd64.tar.gz` veya `linux-arm64.tar.gz` | Arşivi çıkar ve klasördeki **wakehinge-gtk** dosyasını çalıştır. Python 3, PyGObject ve GTK 3 gerekir. |

İndirdiğin dosyanın SHA-256 değerini sürümdeki `SHA256SUMS` ile karşılaştırabilirsin. Mevcut macOS paketleri yerel imza taşır (ad hoc) ve Apple noter onayı yoktur. Gatekeeper ilk açılışı engellerse ve indirdiğin pakete güveniyorsan **Sistem Ayarları → Gizlilik ve Güvenlik** bölümünden WakeHinge için **Yine de Aç** seçeneğini kullan. Kurum tarafından yönetilen Mac’lerde BT onayı gerekebilir. Windows da yayımcıyı tanımadığını belirten bir uyarı gösterebilir. [Apple’ın indirilen uygulamaları açma rehberi](https://support.apple.com/tr-tr/102445)

**Open Book’tan mı geçiyorsun?** WakeHinge’i açmadan önce eski uygulamadan çık. İlk açılışta WakeHinge koruma ve yapay zekâ sinyali tercihlerini aktarır. Kullandığın araçları yeni uygulamadan tekrar bağla. macOS’ta kapak korumasını kullanıyorsan yeniden etkinleştir.

## Güncellemeler

WakeHinge açıldığında ve çalıştığı sürece günde bir kez GitHub’daki herkese açık kararlı sürümü denetler. İstediğin zaman **Güncellemeleri denetle** düğmesine basabilirsin. Panel kurulu sürümü gösterir. Daha yeni bir sürüm varsa cihazına uygun paketi sunar. WakeHinge, GitHub’a sürüm bilgisi almak ve paket indirmek için bağlanır. Görev sinyallerini ve yerel API anahtarını cihazında işler.

**Güncellemeyi indir** ile paket indirilir ve SHA-256 değeri doğrulanır. Mac’te işlerin bitince manuel korumayı ve kapak iznini kapatıp **Yükle ve yeniden aç** düğmesine basabilirsin. Uygulamanın bulunduğu konum doğrudan güncellemeye uygun değilse paketi Finder’da açabilirsin. Windows’ta WakeHinge’den çıkıp ZIP’i önceki kopyanın üzerine çıkar. Linux’ta Debian paketini yazılım yükleyicisiyle aç veya uygulamadan çıkıp taşınabilir arşivi önceki kopyanın üzerine çıkar.

## Korumayı başlat

Paneldeki dil seçicisinden Türkçe veya İngilizceyi seçebilirsin. WakeHinge tercihini hatırlar.

1. **30 dakika**, **1 saat**, **4 saat** veya **Süresiz** seç. macOS’ta **Başlat** düğmesine bas. Windows ve Linux’ta süreyi seçtiğin anda koruma başlar. Süresiz koruma, sen durdurana veya uygulamadan çıkana kadar devam eder.
2. Dizüstünün kapağını kapatacaksan aşağıda işletim sistemine ait satıra bak. Mac’te kapağı kapatmadan önce panelde **Kapak koruması etkin** yazısını bekle.
3. Paneli kapatabilirsin. Yeniden açmak için macOS’ta menü çubuğundaki, Windows’ta bildirim alanındaki simgeyi veya Linux’ta uygulamalar menüsünü kullan. **Korumayı kapat** düğmesi korumayı durdurur. Uygulamadan çıkmak da korumayı sonlandırır.

<p><img src="docs/images/macos-panel.png" width="520" alt="macOS uygulamasında uyku korumasının durumu, süre seçenekleri ve yapay zekâ bağlantıları"></p>

### Kapak kapanınca ne olur?

| Sistem | Davranış |
| --- | --- |
| **macOS** | **Kapak kapalıyken korumaya izin ver** kutusunu işaretle ve yönetici onayını ver. Seçenek açık ve WakeHinge çalışır durumdayken bu onay sonraki görevler için de geçerlidir. Yardımcı süreç, koruma sürerken sistemin uyku ayarını geçici olarak değiştirir. Koruma bittiğinde eski ayarı geri yükler. Hizmet kesilir veya güç kaybı yaşanırsa ayarın geri yüklenmesi için kurtarma mekanizması vardır. Kapağı açınca macOS parola isteyebilir. Kapatma ve yeniden başlatma işletim sisteminin denetimindedir. |
| **Windows** | Panelden **Windows kapak ayarı** düğmesine bas. Kullandığın güç kaynakları için kapak eylemini **Hiçbir şey yapma** olarak ayarla. Bu Windows ayarı, WakeHinge’den çıkınca da geçerlidir. İş sürerken Windows normal kapatmaya devam etmek isteyip istemediğini sorabilir. Modern Standby kullanan cihazlarda pilde çalışma süresi sınırlandırılabilir. [Microsoft güç istekleri](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-powersetrequest) |
| **Linux** | WakeHinge, koruma sırasında systemd-logind’den boşta uykuyu, uyku ve kapatma isteklerini ve logind’in kapak eylemini engellemesini ister. Kapağı masaüstü ortamı yönetiyorsa onun güç ayarlarını da düzenlemen gerekebilir. Sistem izinleri geçerlidir. [systemd-inhibit](https://www.freedesktop.org/software/systemd/man/latest/systemd-inhibit.html) |

Ekran parlaklığını, ekran kilidini ve acil kapanmayı işletim sistemi yönetir. Bilgisayar uyanık kaldığı sürece ekran kapalı ve kilitliyken yerel işler devam edebilir.

## Yapay zekâ araçlarını bağla

Panelde **Claude Code**, **Codex** veya **Gemini CLI** satırındaki **Bağla** düğmesine bas ve o aracı yeniden başlat. WakeHinge, aracın kullanıcı ayarlarına iş olaylarını bildiren kancalar ekler. Codex kullanıyorsan uygulamadaki kanca ayarlarından veya CLI’daki `/hooks` menüsünden kancaları inceleyip onayla. WakeHinge’i başka klasöre taşırsan bağlantıyı yeniden kur. [Claude Code kancaları](https://code.claude.com/docs/en/hooks) · [Codex kancaları](https://learn.chatgpt.com/docs/hooks) · [Gemini CLI kancaları](https://geminicli.com/docs/hooks/reference/)

Koruma açıkken yerel yapay zekâ sinyallerine izin ver. Bağlanan araç, kendi adını, iş olayını ve yerel oturum kimliğini bilgisayarındaki WakeHinge uygulamasına iletir. Codex varsa tur kimliğini de iletir. İstem ve yanıt içerikleri bu isteklere eklenmez. Bitiş sinyali gelmezse koruma son başlangıç veya etkinlik sinyalinden iki saat sonra sona erer. Yapay zekâ sinyallerini kapattığında araçlardan gelen istekler temizlenir, manuel koruman devam eder. Bir araca ait kancaları kaldırmak için panelden bağlantısını kes.

Normal ChatGPT, Claude veya Gemini sohbetleri ya da kanca desteği olmayan bir araç için manuel koruma başlatabilirsin.

### Yapay zekâ asistanına gönderebileceğin istem

**Yapay zekâ bağlantıları** bölümünde **Yapay zekâ için istemi kopyala** düğmesine bas. Metni sohbetine yapıştır ve köşeli parantezli alanı kendi görevinle değiştir. Aşağıdaki metni de kopyalayabilirsin.

```text
Bilgisayarımı uyanık tutmak için WakeHinge kullanıyorum. Görevim şu: [yapılacak işi yaz].

Kullandığın yerel araç zaten WakeHinge’e bağlıysa görevi normal şekilde yürüt. Araç, iş başladığında ve bittiğinde kancaları aracılığıyla sinyal gönderir. Bunun yerine kullanmaya yetkili olduğun bir yerel WakeHinge API bağlantın varsa tek bir görev oluştur, çalışırken yenile ve iş tamamlandığında, hata verdiğinde veya iptal edildiğinde o görevi sonlandır. Korumayı kapatırsam bu tercihime uy.

Bu sohbetten WakeHinge’e sinyal gönderemiyorsan işe başlamadan söyle ki manuel korumayı başlatabileyim. Benden sohbete API anahtarı yapıştırmamı isteme. Korumanın etkin olduğunu ancak doğrulayabiliyorsan söyle.
```

### Kendi uygulamanı bağla

WakeHinge çalışırken panelden yerel API anahtarını kopyala. Aşağıdaki istekleri `http://127.0.0.1:47653` adresine `Authorization: Bearer <anahtar>` başlığıyla gönder. Yerel hizmet yeniden başladığında anahtar yenilenir.

| İstek | Davranış |
| --- | --- |
| `POST /api/jobs` | `Content-Type: application/json` ile `{"name":"Model eğitimi"}` gönder. Yanıtta işin `id` ve `expiresAt` değerleri gelir. |
| `PUT /api/jobs/<id>` | İş sürerken yaklaşık 10 saniyede bir gönder. Her yenileme korumayı 35 saniye uzatır. |
| `DELETE /api/jobs/<id>` | İş bittiğinde bu işe ait korumayı bırakır. |

`409` kullanıcının korumayı veya yapay zekâ sinyallerini kapattığını, yenileme sırasında `404` iş kimliğinin artık geçersiz olduğunu, `503` işletim sisteminin korumayı başlatamadığını bildirir.

## Geliştirme

Çekirdek Go ile yazılmıştır. Yerel arayüz macOS’ta AppKit, Windows’ta Win32 ve Linux’ta GTK kullanır. Test komutları, sürüm paketlerini derleme ve kapak davranışını gerçek cihazda kontrol etme adımları katkı rehberindedir. [Katkı rehberi](CONTRIBUTING.md) · [Sorun bildir](https://github.com/zaimcompany/wakehinge/issues/new/choose) · [Güvenlik bildirimi](SECURITY.md)

WakeHinge bir ZAIM.COMPANY projesidir ve MIT lisansıyla dağıtılır. [GitHub deposu](https://github.com/zaimcompany/wakehinge) · [Lisans](LICENSE)
