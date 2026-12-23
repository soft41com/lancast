<p align="center">
  <img src="assets/lancast.png" alt="LANcast Logo" width="112" height="112" />
</p>

<h1 align="center">LANcast — Platform Bağımsız Bilişim Sınıfı Kontrol &amp; WebRTC Ekran Paylaşım Sistemi</h1>

<p align="center">
  <strong>Windows ve Linux (Pardus / Ubuntu) bilişim laboratuvarları için Go + WebRTC 1-to-N SFU tabanlı, tamamen çevrimdışı (LAN-only), düşük gecikmeli sınıf yönetim ve ekran paylaşım yazılımı.</strong>
</p>

---

## Genel Bakış

**LANcast**, 15–30+ bilgisayarlı bilişim sınıflarında öğretmenin sınıfı tek bir web panelinden yönetmesini sağlayan, dış bağımlılıksız iki hafif Go ikilisinden oluşur:

- **Öğretmen Sunucusu (`lancast.exe` / `lancast`):** Gömülü web arayüzü (`go:embed`), sıfır yeniden kodlamalı (**zero-reencode**) WebRTC 1-to-N SFU medya motoru (`pion/webrtc/v4`), WebSocket sinyalleşme/kontrol merkezi ve yerel ağ otomatik keşif (UDP discovery) servisini tek dosyada barındırır.
- **Öğrenci Ajanı (`lancast-agent-bg.exe` / `lancast-agent`):** Öğrenci bilgisayarlarında sessizce arka planda çalışır; ekran izleme, uzaktan fare/klavye kontrolü, tam ekran kiosk yayın açma, siyah kilit ekranı, kilitli ses politikası, genel kamera engeli, masaüstüne dosya alma ve masaüstü mesaj penceresi görevlerini yerine getirir.

İnternet bağlantısı, STUN/TURN sunucusu, veritabanı veya harici çalışma zamanı (Node.js, Python, .NET vb.) **gerektirmez**.

---

## Temel Özellikler

### 1. Düşük Gecikmeli WebRTC Ekran Paylaşımı (1-to-N SFU)
- **Sıfır Yeniden Kodlama (Zero-Reencode):** Öğretmen tarayıcısı görüntüyü sunucuya **yalnızca 1 kez** gönderir; Go SFU sunucusu gelen ham RTP paketlerini (`TrackLocalStaticRTP`) yeniden kodlamadan bağlı tüm öğrenci oturumlarına çoğaltır (100–200 ms gecikme, minimum CPU yükü).
- **Otomatik Keyframe (PLI):** Yayına sonradan katılan veya yeniden başlayan bilgisayarlar için öğretmene otomatik `PictureLossIndication (PLI)` gönderilerek görüntü anında netleştirilir.
- **Kalite Kontrolleri:** 720p / 1080p / Orijinal çözünürlük, 15 / 30 FPS, yayın sırasında canlı değiştirilebilir 2–8 Mbps maksimum bitrate (`contentHint = 'detail'` ile keskin metin/kod görünümü) ve opsiyonel sistem/sekme sesi paylaşımı.
- **Otomatik Tam Ekran Kiosk & Klavye/Fare Kilidi:** Yayın başladığında bağlı tüm öğrenci bilgisayarlarında (diğer açık pencerelerin ve görev çubuğunun en üstünde) tam ekran yayın penceresi otomatik açılır ve öğrenci klavye/faresi kilitlenir. Yayın durdurulduğunda pencere kapanır ve öğrenciler kaldıkları masaüstüne/programlara geri döner.
- **Yeniden Başlatma Koruması:** Yayın sürerken yeniden başlatılan bir öğrenci bilgisayarı açılır açılmaz yayına otomatik dahil olur.
- **Hızlı Sınıf Kontrolü (Ekranı Karart / Duyuru):** Tek tıkla tüm öğrenci ekranlarını karartıp özel mesaj (*"Beni Dinleyin"*, *"Tahtaya Bakın"* vb.) gösterebilir, iptal edildiğinde masaüstüne döndürebilirsiniz.

### 2. Ekran İzleme Duvarı & Uzaktan Kontrol
- **Canlı İzleme Izgarası:** Bağlı tüm öğrenci bilgisayarları bilgisayar adına göre doğal alfabetik sırayla (`PC-1`, `PC-2`, ..., `PC-10`) ve varsayılan **5 sütun** (2/3/4/5 seçilebilir) görünümünde takip edilir. İzleme sekmesi kapalıyken öğrenci bilgisayarlarında ekran yakalama durdurulur (0 CPU / 0 ağ yükü).
- **Yüksek Netlikte Uzaktan Bağlanma & Kontrol:** Herhangi bir öğrenci ekranına tıklayarak orijinal çözünürlükte (Windows Per-Monitor-V2 DPI farkındalığı ile net metin) canlı kontrol penceresi açabilirsiniz.
  - Öğretmen kontrolündeyken öğrencinin fiziksel klavye ve faresi otomatik kilitlenir; yalnızca öğretmenin fare ve klavye komutları (Türkçe karakterler ve `Ctrl+C/V/A` kısayolları dahil) işlenir.
  - Aktif kontrol durumunu belli eden beyaz çerçeveli turuncu fare oku imleci ve tek tıkla **Tam Ekran** modu bulunur.
- **Tekil & Toplu Ekran Kilitleme:** Bir öğrenciyi veya tüm sınıfı tek tıkla kilitleyebilirsiniz. Kilitlenen öğrenci ekranı tamamen siyah olur, fare gizlenir, klavye/fare kilitlenir ve ekranda **gezinen kilit ikonu + "EKRAN KİLİTLENDİ"** bilgisi gösterilir.
- **Güç Yönetimi:** Öğrenci kartlarındaki veya üst araç çubuğundaki açılır **İşlemler ▾** menüsünden onaylı (özel modal pencereli) **Yeniden Başlat** ve **Kapat** komutları gönderilebilir.

### 3. Kilitli 3 Seçenekli Ses Yönetimi & Genel Kamera Kontrolü
- **Genel & Öğrenci Bazlı 3 Modlu Ses Politikası:**
  - **Sesi Kıs (Kilitli — Varsayılan):** Öğrenci bilgisayarının sesini kısar, ses düzeyini `%0` seviyesinde kilitler; görev çubuğundaki (saat yanındaki) hoparlör ikonuna tıklamayı, ses açılır penceresini (`Ses Düzeyi Denetimi` / `SndVol`) ve klavyedeki ses tuşlarını (`Volume Up` / `Volume Mute`) anlık olarak engeller, harici değişiklikleri `IAudioEndpointVolumeCallback` ile `0 ms` gecikmeyle anında geri çevirir (Windows'ta saf Go Core Audio COM + düşük seviyeli kanca ile 0 CPU yükü; Linux'ta `wpctl` / `pactl` / `amixer`).
  - **Sesi Aç (Kilitli):** Sesi açar ve öğrencinin kısmasını engeller.
  - **Öğrenciye Bırak:** Ses kontrolünü serbest bırakır.
  - Her öğrenci kartının üst başlığında (`WIN` / `LINUX` etiketinin yanında) renkli hoparlör ikonu ve kart altında açılır **Ses ▾** menüsü bulunur.
- **Genel Kamera Politikası (Varsayılan Kapalı):** Kamera kullanımı tüm sınıf için tek noktadan yönetilir ve sunucu açılışında varsayılan olarak **KAPALI** başlar (Windows gizlilik izni + yönetici yetkisinde PnP aygıt engeli; Linux `/dev/video*`).

### 4. Öğrenci Masaüstüne Dosya Paylaşımı
- **Dosya Paylaşımı** sekmesinden sürükle-bırak veya çoklu dosya seçimiyle (150 MB'a kadar) tüm sınıfa ya da seçili öğrenci bilgisayarına dosya gönderilebilir.
- İsteğe bağlı alt klasör (örn. `Masaüstü\DersDosyalari`) belirlenebilir; ajan Windows (`SHGetKnownFolderPath`) ve Linux (`xdg-user-dir DESKTOP`) gerçek Masaüstü yolunu otomatik bulup dosyayı kaydeder.
- Öğretmen panelinde kaç bilgisayara başarıyla kaydedildiği canlı takip edilir (`X/Y Masaüstüne Kaydedildi`), **Tekrar Gönder** ve **Sil** işlemleri yapılabilir.

### 5. Modern Mesaj & Tıklanabilir Link Gönderimi
- Tüm sınıfa veya tek bir öğrenciye mesaj ve link gönderilebilir; istenirse bağlantı öğrenci tarayıcısında **otomatik açılır**.
- Öğrenci bilgisayarında en üst katmanda modern tasarımlı **"ÖĞRETMENDEN MESAJ VAR"** penceresi (Windows WPF / Linux Tkinter) ve tıklanabilir **Bağlantıyı Aç ↗** kartı gösterilir.
- Gönderilen mesajlar geçmiş listesinde (`localStorage`) saklanır ve tek tıkla **Tekrar Gönder** yapılabilir.

### 6. Ayarlar, Güvenlik & Tek Tıkla Otomatik Kurulum
- **Ayarlar Sekmesi:**
  - **Açılışta PIN / Şifre Sor:** İsteğe bağlıdır (kalıcı olarak `config.json` dosyasına kaydedilir). Kapalıyken öğretmen bilgisayarından (`localhost`) şifresiz giriş yapılır; yerel ağdaki diğer bilgisayarlardan `/teacher` erişimi her zaman PIN ile korunur.
  - **PIN / Şifre Değiştirme** ve **🌙 Koyu Tema / ☀ Açık Tema** seçimi.
  - **Öğrenci Ajanlarını Uzaktan Güncelle (OTA):** Yeni derlenen `lancast-agent-bg.exe` (Windows) veya `lancast-agent` (Linux) dosyasını doğrudan Ayarlar sekmesinden yükleyerek bağlı tüm (veya seçili) öğrenci ajanlarını SHA-256 ve PE/ELF doğrulamasıyla tek tıkla otomatik güncelleyip yeniden başlatabilirsiniz.
  - **Deep Freeze Toplu Kontrolü:** **Hepsini Pasif Yap** ve **Hepsini Aktif Yap** butonlarıyla bağlı tüm Windows öğrenci bilgisayarlarında `C:\Windows\pasifyap.exe` veya `C:\Windows\aktifyap.exe` dosyalarını onaylı şekilde topluca çalıştırabilir ve sonuçlarını canlı takip edebilirsiniz.
- **Tek Tıkla Kalıcı Kurulum & Otomatik Başlatma:** Hem `lancast.exe` hem `lancast-agent-bg.exe` ilk çalıştırmada kendini kalıcı klasöre kurar, işletim sistemi başlangıcına eklenir ve bilgisayar her açıldığında otomatik çalışır.
- **Otomatik Ağ Keşfi (UDP Discovery):** Öğretmen bilgisayarının IP adresi değişse bile öğrenci ajanları tüm yerel alt ağ yayın adresleri üzerinden öğretmen sunucusunu otomatik bulur ve yeniden bağlanır.

---

## Proje Yapısı

```text
lancast/
├── main.go                       # Öğretmen sunucusu, HTTP/API uç noktaları, gömülü web dosyaları
├── server_install.go             # Öğretmen sunucusu tek tıkla kurulum & yapılandırma (config.json)
├── server_install_windows.go     # Windows otomatik başlatma (Run), masaüstü kısayolu, tek-örnek kilidi
├── server_install_linux.go       # Linux XDG autostart ve masaüstü kısayolu
├── rsrc_windows_amd64.syso       # Windows EXE içine gömülen öğretmen+göz ikonu PE kaynağı
├── assets/
│   ├── lancast.png               # 256x256 şeffaf uygulama ikonu
│   └── lancast.ico               # Çok boyutlu (16px–256px) Windows ikonu
├── sfu/
│   ├── hub.go                    # WebSocket yönetimi, kimlik doğrulama, dinamik LAN IP tespiti
│   ├── webrtc.go                 # Pion WebRTC v4 1-to-N SFU, RTP çoğaltma, otomatik PLI yönetimi
│   └── lab.go                    # Ajan kayıtları, izleme duvarı, uzaktan kontrol, ses/kamera/dosya/mesaj
├── cmd/agent/
│   ├── main.go                   # Öğrenci ajanı giriş noktası, otomatik keşif, yeniden bağlanma, ses bekçisi
│   ├── screen.go                 # CGO'suz ekran yakalama (kbinani/screenshot) ve JPEG ölçekleme
│   ├── install*.go               # Öğrenci ajanı tek tıkla kurulum, güncelleme ve kaldırma (-uninstall)
│   ├── update.go                 # Uzaktan (OTA) güvenli ajan indirme, SHA-256 + PE/ELF doğrulama ve atomik geçiş
│   ├── control_windows.go        # Windows SendInput, klavye/fare kancası, Core Audio COM, kamera, güç
│   ├── control_linux.go          # Linux xdotool, xinput kilidi, PipeWire/PulseAudio/ALSA, kamera, güç
│   ├── lockscreen_*.go           # Siyah kilit ekranı ve gezinen kilit ikonu (Win32 GDI / Linux Tkinter)
│   ├── viewer_*.go               # Ekran paylaşımı & karartma için tam ekran kiosk tarayıcı yönetimi
│   └── msgwindow_*.go            # Modern "Öğretmenden Mesaj Var" masaüstü penceresi (WPF / Tkinter)
├── web/
│   ├── teacher.html              # Öğretmen kontrol paneli (5 sekme + uzaktan kontrol + özel onay modalı)
│   ├── student.html              # Öğrenci WebRTC izleme ekranı & bildirim kartı
│   ├── style.css                 # Koyu & Açık tema stilleri (harici CDN yok, %100 çevrimdışı)
│   ├── app.js                    # Saf Vanilla JS istemci (WebRTC, WebSocket, uzaktan kontrol, dosya yükleme)
│   ├── favicon.ico / favicon.png # Gömülü tarayıcı sekmesi ikonu
├── build.ps1 / build.sh          # Windows ve Linux çapraz derleme betikleri
├── Makefile                      # Make hedefleri
└── go.mod / go.sum               # Go modül tanımları
```

---

## Kurulum ve Kullanım

### 1. Derleme (Gereksinim: Go 1.22+)

Tüm Windows ve Linux ikililerini tek komutla `dist/` klasörüne derleyebilirsiniz (`CGO_ENABLED=0`, C derleyicisi gerekmez):

**Windows (PowerShell):**
```powershell
.\build.ps1
```

**Linux / macOS:**
```bash
chmod +x build.sh
./build.sh
# veya
make all
```

Üretilen dosyalar (`dist/`):
| Dosya | Platform | Açıklama |
| --- | --- | --- |
| `dist/lancast.exe` | Windows (Öğretmen) | İkonlu, penceresiz, tek tıkla kurulan öğretmen sunucusu |
| `dist/lancast` | Linux (Öğretmen) | Linux öğretmen sunucusu |
| `dist/lancast-agent-bg.exe` | Windows (Öğrenci) | Penceresiz arka plan öğrenci ajanı (önerilen) |
| `dist/lancast-agent.exe` | Windows (Öğrenci) | Konsol günlükleriyle çalışan test sürümü |
| `dist/lancast-agent` | Linux / Pardus (Öğrenci) | Linux öğrenci ajanı |

---

### 2. Öğretmen Bilgisayarına Kurulum

`dist\lancast.exe` dosyasına (Linux'ta `./dist/lancast`) **yalnızca bir kez** çift tıklayın:
1. Kendini `%LOCALAPPDATA%\LANcastServer\lancast.exe` (yöneticiyse `C:\ProgramData\LANcastServer\`) klasörüne kopyalar ve Windows başlangıcına ekler.
2. Masaüstüne **LANcast Öğretmen Paneli** kısayolu oluşturur ve tarayıcıda **http://localhost:8090/teacher** adresini açar (varsayılan PIN: **`1234`**).
3. Öğretmen bilgisayarı bundan sonra her açıldığında sunucu arka planda otomatik başlar.

- Özel PIN ile kurmak için: `.\dist\lancast.exe -pin 5829`
- Kaldırmak için: `.\dist\lancast.exe -uninstall`
- Kurulum yapmadan tek seferlik çalıştırma: `.\dist\lancast.exe -no-install`

---

### 3. Öğrenci Bilgisayarlarına Kurulum

Öğrenci bilgisayarında **yalnızca bir kez** çalıştırmanız yeterlidir (USB bellekten doğrudan çift tıklanabilir):

- **Windows:** `dist\lancast-agent-bg.exe` dosyasına çift tıklayın.
  - Kendini `%LOCALAPPDATA%\LANcast\` (yöneticiyse `C:\ProgramData\LANcast\`) konumuna kurar, Windows başlangıcına ekler, arka planda çalışıp öğretmen sunucusunu yerel ağda otomatik bularak bağlanır.
- **Linux / Pardus:**
  ```bash
  chmod +x ./lancast-agent
  ./lancast-agent
  # Önerilen yardımcı paketler (uzaktan kontrol, kilitleme ve pencere öne alma için):
  sudo apt install -y xdotool xinput wmctrl python3-tk
  ```
- **Özel PIN ile USB'den Toplu Çift Tıklama Kurulumu:** `lancast-agent-bg.exe` dosyasının yanına `lancast-config.json` koymanız yeterlidir:
  ```json
  {
    "pin": "5829",
    "server": ""
  }
  ```
- **Güncelleme:** Yeni sürüm ajanı öğrenci PC'de 1 kez çalıştırdığınızda eski kurulumu otomatik durdurup üzerine günceller.
- **Kaldırma:** `.\lancast-agent-bg.exe -uninstall` (Linux: `./lancast-agent -uninstall`).

---

## Komut Satırı Parametreleri

### Öğretmen Sunucusu (`lancast`)
| Parametre | Varsayılan | Açıklama |
| --- | --- | --- |
| `-port` | `8090` | HTTP ve WebSocket sunucu portu (IPv4 `0.0.0.0`) |
| `-pin` | `1234` | Öğretmen paneli ve ajan güvenlik PIN/şifresi |
| `-udp-min` / `-udp-max` | `50000` / `50100` | WebRTC medya akışı UDP port aralığı |
| `-discovery-port` | `8081` | Öğrenci ajanı LAN otomatik keşif UDP portu |
| `-no-install` | `false` | Kurulum yapmadan tek seferlik çalıştırır |
| `-uninstall` | `false` | Kurulu sunucuyu, kısayolu ve başlangıç kaydını kaldırır |

### Öğrenci Ajanı (`lancast-agent`)
| Parametre | Varsayılan | Açıklama |
| --- | --- | --- |
| `-server` | *(otomatik)* | Sunucu adresi (boşsa yerel ağda UDP ile otomatik bulunur) |
| `-pin` | `1234` | Sunucu bağlantı PIN/şifresi |
| `-name` | *(bilgisayar adı)* | Panelde görünecek masa/bilgisayar adı |
| `-discovery-port` | `8081` | Otomatik keşif UDP portu |
| `-thumb-ms` | `1500` | İzleme duvarı kare yenileme aralığı (ms) |
| `-remote-fps` | `12` | Uzaktan bağlantı kare hızı (FPS) |
| `-no-install` / `-uninstall` | `false` | Kurulumsuz çalıştırma / kaldırma |

---

## Güvenlik Duvarı (Firewall) Ayarları

Öğretmen bilgisayarında şu portlara izin verilmelidir:
- **TCP `8090`**: Web arayüzü, WebSocket ve dosya paylaşımı
- **UDP `8081`**: Öğrenci ajanı yerel ağ otomatik keşfi
- **UDP `50000–50100`**: WebRTC ekran paylaşımı medya akışı

### Windows (`netsh` — Yönetici PowerShell)
```powershell
netsh advfirewall firewall add rule name="LANcast HTTP-WS (TCP 8090)" dir=in action=allow protocol=TCP localport=8090
netsh advfirewall firewall add rule name="LANcast Discovery (UDP 8081)" dir=in action=allow protocol=UDP localport=8081
netsh advfirewall firewall add rule name="LANcast WebRTC (UDP 50000-50100)" dir=in action=allow protocol=UDP localport=50000-50100
```

### Linux (`ufw`)
```bash
sudo ufw allow 8090/tcp comment "LANcast HTTP/WS"
sudo ufw allow 8081/udp comment "LANcast Discovery"
sudo ufw allow 50000:50100/udp comment "LANcast WebRTC"
sudo ufw reload
```

---

## Teknoloji Yığını

- **Backend & SFU:** Go 1.22+, `github.com/pion/webrtc/v4`, `github.com/pion/rtcp`, `github.com/gorilla/websocket`
- **Öğrenci Ajanı:** Saf Go (`CGO_ENABLED=0`), `github.com/kbinani/screenshot`, `golang.org/x/image/draw`, Windows Win32 API (GDI, `SendInput`, `SetWindowsHookExW`, Core Audio COM, WPF) ve Linux X11/Wayland araçları
- **Frontend:** Saf HTML5, CSS3 (Koyu & Açık tema), Vanilla JavaScript — sıfır npm/build bağımlılığı, `go:embed` ile tek binary
