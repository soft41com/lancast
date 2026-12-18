# Proje: Platform Bağımsız (Windows/Linux) WebRTC Yerel Ağ Ekran Paylaşım Sistemi

## 1. Proje Amacı
Aynı yerel ağdaki (LAN) 15-30 öğrenci bilgisayarına (Windows ve Linux uyumlu), öğretmen bilgisayarının ekranını **WebRTC (1-to-N SFU mimarisi)** kullanarak 100-200 ms gecikmeyle, donmasız ve kurulumsuz (tarayıcı üzerinden) aktaran bir sınıf ekran paylaşım yazılımı geliştir.

## 2. Teknoloji Yığını ve Mimari
- **Backend & SFU Sunucusu:** **Go (Golang 1.22+)**
  - WebRTC motoru: `github.com/pion/webrtc/v4`
  - Sinyalleşme (Signaling) ve Kontrol: `github.com/gorilla/websocket`
  - Web arayüzü dosyaları Go'nun `embed` paketiyle tek bir çalıştırılabilir dosya (`lancast` / `lancast.exe`) içine gömülecek.
- **Frontend (Öğretmen & Öğrenci):** Saf HTML5, CSS3 (modern koyu tema) ve Vanilla JavaScript (harici build/npm süreci olmadan).

### Neden Bu Mimari?
- **Sıfır Kurulum & Tam Linux/Windows Uyumu:** Öğrenci bilgisayarlarına hiçbir program kurulmaz, sadece tarayıcıdan `http://<ogretmen-ip>:8080` adresine girilir.
- **Güvenli Bağlam (Secure Context) Avantajı:** Öğretmen, sunucuyu kendi bilgisayarında çalıştırıp `http://localhost:8080/teacher` adresinden girdiği için tarayıcı `getDisplayMedia()` API'sine SSL/HTTPS sertifikası gerekmeden doğrudan izin verir. Öğrenciler sadece izleyici olduğu için `http://<ogretmen-ip>:8080` üzerinden sorunsuz bağlanır.
- **SFU (Selective Forwarding Unit) Mantığı:** Öğretmen tarayıcısı görüntüyü Go sunucusuna **sadece 1 kez** gönderir. Go sunucusu gelen RTP paketlerini yeniden kodlamadan (re-encoding yapmadan, sıfır CPU yüküyle) bağlı olan tüm öğrenci WebRTC oturumlarına (`TrackLocalStaticRTP`) çoğaltarak iletir.

## 3. Temel Özellikler

### A. Go Sunucusu (`main.go` ve `sfu/`)
- **Tek Bağlantıdan Çoklu Yayın:** Öğretmenden gelen video (ve opsiyonel ses) track'ini yakala, yeni bağlanan her öğrenciye otomatik olarak bu track'i ekle.
- **Keyframe (PLI) Yönetimi:** Yeni bir öğrenci yayına sonradan katıldığında veya görüntü bozulduğunda, sunucu öğretmene otomatik olarak `PictureLossIndication (PLI)` paketi göndererek görüntünün anında netleşmesini sağlasın.
- **Yerel IP Tespiti:** Uygulama başladığında bilgisayarın yerel ağ IP adresini (örn. `192.168.1.50`) otomatik tespit edip terminalde ve öğretmen panelinde öğrencilerin gireceği linki (`http://192.168.1.50:8080`) göstersin.
- **Tamamen Çevrimdışı (LAN Only):** İnternet bağlantısı olmadan çalışmalı; STUN/TURN sunucusu zorunlu tutulmamalı (boş `ICEServers` listesi ile yerel ağ adayları kullanılmalı).

### B. Öğretmen Paneli (`/teacher`)
- **Yayın Kontrolleri:** "Ekran Paylaşımını Başlat" (`getDisplayMedia`) ve "Yayını Durdur" butonları.
- **Kalite Seçenekleri:** Paylaşım öncesi FPS (15, 30 FPS) ve çözünürlük kısıtlaması (720p, 1080p) ile maksimum bitrate ayarı (örn. 2-5 Mbps).
- **Canlı İzleyici Takibi:** Bağlı olan öğrenci sayısını ve öğrencilerin tarayıcıda girdiği isim/masa numarasını (veya IP adresini) canlı liste halinde gösterme.
- **Sınıf Kontrol Komutları (WebSocket üzerinden):**
  - **Ekranı Karart / Mesaj Göster:** Öğretmen tek tıkla tüm öğrenci ekranlarını siyah yapıp ekrana özel bir duyuru (örn. "Beni Dinleyin") yazdırabilsin.
  - **Otomatik Tam Ekran İsteği:** Öğrenci ekranında tek tıkla tam ekran butonu.

### C. Öğrenci Ekranı (`/`)
- **Otomatik Bağlanma ve Yeniden Bağlanma:** Öğretmen yayını henüz başlatmadıysa "Öğretmen yayını bekleniyor..." ekranı görünsün. Yayın başladığında veya ağda anlık kopma olduğunda sayfa yenilemeye gerek kalmadan otomatik bağlansın.
- **Düşük Gecikme Oynatma:** `<video autoplay playsinline muted>` etiketiyle tarayıcı otomatik oynatma engeline takılmadan yayını başlatsın (ses açma ve tam ekran butonları alt köşede gizlenebilir bir çubukta olsun).
- **İsteğe Bağlı Masa Adı:** Öğrenci ilk girişte (veya URL parametresiyle `/?name=PC-05`) bilgisayar adını belirtebilsin; tarayıcı bunu `localStorage` içinde saklasın.

## 4. Teknik Detaylar ve Hata Yönetimi
- Eşzamanlı bağlantı güvenliği için Go tarafında `sync.RWMutex` kullanarak `PeerConnection` haritasını (map) thread-safe yönet.
- Bir öğrenci tarayıcıyı kapattığında veya bağlantısı koptuğunda (`ICEConnectionStateDisconnected` / `Failed`), ilgili WebRTC oturumunu ve bellek kaynaklarını temizle.
- Hem Windows (`GOOS=windows GOARCH=amd64`) hem Linux (`GOOS=linux GOARCH=amd64`) için derleme komutlarını içeren bir `Makefile` veya build scripti ekle.
- Linux (`ufw`) ve Windows (`netsh`) için 8080 (HTTP/WS) ve WebRTC UDP portlarına izin veren kısa bir kurulum rehberi (`README.md`) oluştur.

## 5. Teslimat Planı
Önce proje klasör yapısını oluştur. Ardından sırasıyla:
1. `go.mod` ve Go SFU sunucusu (`main.go`, `sfu/hub.go`, `sfu/webrtc.go`)
2. Gömülü arayüz dosyaları (`web/teacher.html`, `web/student.html`, `web/style.css`, `web/app.js`)
3. Derleme talimatları ve `README.md`

Tüm kodları eksiksiz, doğrudan `go run .` ile çalışacak şekilde yaz. Başla.