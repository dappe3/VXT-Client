# VXT Client 3.1.0

Bu klasör geliştiriciler içindir. Oyuncular yalnızca EXE kullanır. Başlatıcı Windows x64 için derlenir. WebView2 Runtime ve Windows API’lerini kullanır. Yazı tipleri, VXT görselleri, Türkçe arayüz, katalog ve lisans metinleri uygulamaya gömülür.

## Windows’ta derleme

Bu sürüm Go 1.25.5 ile oluşturuldu. Kaynak klasöründe PowerShell açın. İlk derleme için internet bağlantısı gerekir.

~~~powershell
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go mod download
go mod verify
go vet -buildvcs=false ./...
go test -buildvcs=false -count=1 ./...
go build -buildvcs=false -trimpath -ldflags="-H=windowsgui -s -w" -o VXT-Client-3.1.0.exe .
~~~

Uygulama simgesi ve sürüm bilgileri rsrc_windows_amd64.syso dosyasında hazırdır. Kaynak dosyasını yeniden üretmek isterseniz şu komutu kullanın.

~~~powershell
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --manifest gui --product-version 3.1.0.0 --file-version 3.1.0.0 --file-description "VXT Client" --product-name "VXT Client" --original-filename VXT-Client-3.1.0.exe --icon icon.png
~~~

Derleme kod imzası üretmez. Farklı bir sürüm derlendiğinde beklenen SHA-256 değeri de değişebilir.

## Testler

Standart testler kullanıcı ayarlarını, sürüm geçişlerini, favorileri, yerel isimleri, sunucu kaydını, dosya doğrulamayı, onarımı, iptali ve yedeklemeyi geçici dizinlerde sınar. Linux'taki ek TestLaunchWithJava testi JDK 21 ile örnek bir sınıf çalıştırır.

İnternet üzerinden 27 sürümün Mojang bildirimlerini doğrulamak için aşağıdaki ek testleri çalıştırın. İlk test dosya listeleri, Java bileşenleri, boyutlar ve komut satırı parametrelerini kontrol eder. İkincisi varsayılan sürüm için örnek üç dosya indirir. Bu testler oyunu açmaz.

~~~powershell
$env:VXT_LIVE_MATRIX = "1"
$env:VXT_LIVE_TEST = "1"
go test -buildvcs=false -count=1 -v -timeout 10m -run "TestVersionMatrix|TestLiveManifests" .
Remove-Item Env:VXT_LIVE_MATRIX
Remove-Item Env:VXT_LIVE_TEST
~~~

Önceden kaydedilmiş bildirimlerle çevrimdışı test için VXT_MATRIX dizini her sürüm için <sürüm>.json, her Java bileşeni için <bileşen>.json ve her varlık dizini için assets-<kimlik>.json içerir. VXT_TEST_METADATA, varsayılan sürümün client.json, jre.json ve index.json dosyalarını içeren isteğe bağlı ayrı dizindir.

## Fabric kataloğu

mods.json dosyası 27 sürüm için sabit bir katalogdur. Her sürümdeki Options listesi mod sürümünü, dosyayı, ön sürüm işaretini ve ek gereksinimleri belirtir. Files kayıtları HTTPS adresi, boyut ve SHA-512 içerir. Classpath yalnızca Fabric bileşenlerini ekler. Gömülü Minecraft kataloğu releases.json içinde korunmuştur.

mods.go tüm seçimleri yerel katalogdan yeniden çözer. Mod seçilmezse Vanilla başlatılır. Modlu başlatma ve onarım için ayrı kullanıcı onayı gerekir. Modlu oturumlarda Fabric Loader 0.20.1 ve KnotClient kullanılır. Geçici mods klasörü fabric.modsFolder ile belirtilir. Bu klasör dosya seçimini ayırır. Modlar oyunun yetkileriyle çalışır. Oturum verilerini tespit etmek için oyun.log dosyasına bakılabilir.

Katalog kaynakları https://meta.fabricmc.net/ ve https://api.modrinth.com/ adresleridir. Katalog değişikliği yeni derleme gerektirir. Paket kodu biçimi VXT3/oyun_sürümü/mod_anahtarı,mod_anahtarı şeklindedir. Modlar kendilerine ait lisanslara tabidir ve bu arşivde dağıtılmaz.

Mod dosyalarının bir örneğini indirip önbellek ve oturum klasörünü sınamak için şu ek testi çalıştırın. Bu test oyun veya mod başlatmaz.

~~~powershell
$env:VXT_LIVE_MODS = "1"
go test -buildvcs=false -count=1 -v -timeout 10m -run TestLiveMods .
Remove-Item Env:VXT_LIVE_MODS
~~~

## Kaynak düzeni

- main_windows.go yerel pencereyi, WebView2 bağlantısını ve isteğe bağlı masaüstü kısayolunu yönetir.
- assets.go ve web/ gömülü arayüzü oluşturur. Arayüz masaüstü köprüsü gerektirir.
- app.go ayarları, profilleri, günlükleri ve oyun sürecini yönetir.
- catalog.go ve releases.json sürümlerin sabit bildirimlerini ve otomatik Java seçimini içerir. Sürüm kataloğu bu derlemeye aittir. Yeni sürümler yeni derleme gerektirir.
- download.go resmî HTTPS adreslerini ve Mojang bildirimlerinde belirtilen boyut ve SHA-1 değerlerini denetler. İndirilen veya kopyalanan içerikler doğrulanır. Olağan açılışta mevcut varlık nesneleri boyutla kontrol edilir. Onarımda içerikleri de doğrulanır.
- server.go mevcut sunucu listesini koruyarak VXT SMP kaydını ekler ve durum sorgusunu yapar.
- backup.go seçili sürüm için kullanıcı isteğiyle yerel dünya yedeği oluşturur.
- licenses/ üçüncü taraf lisans metinlerini içerir.

Paket bir Minecraft veya Java dağıtımı içermez. Uygulama Microsoft kimlik bilgilerini işlemez. Sunucunun yerel profilleri ve seçilen oyun sürümünü desteklemesi gerekir.


## Grafik modlarının uyumluluk testi

3.0.1 sürümünde 26.2 ve 26.1.2 için Sodium, Sodium Extra ve Reese’s Sodium Options birlikte sabitlendi. 1.21.2 ve 1.21.3 eşleştirmeleri de yenilendi. Katalog güncellemesinde hem depends hem breaks kuralları kontrol edilmelidir. Dosya bütünlüğü tek başına uyumluluğu göstermez.

Kaynak klasörünün içindeki checks/check.py ve checks/FabricCheck.java yerel geliştirici testleridir. Başlatıcı bunları kullanmaz. Testte Python 3, JDK 21, katalogdaki Fabric Loader JAR dosyası ve istenen modların yerel kopyaları gerekir. İlk parametre, katalogdaki dosya adlarıyla hazırlanmış önbellektir. Ek parametreler kontrol edilecek Minecraft sürümleridir. Varsayılan denetim grafik grubu ve bağımlılıklarına bakar. VXT_FULL_MOD_CHECK=1 ayrıca o sürüme ait tüm dosyaları gerektirir.

~~~powershell
python checks/check.py "$env:LOCALAPPDATA/VXTClient/modules" 26.2
~~~

Test dosya boyutlarını ve SHA-512 değerlerini doğrular. Mod ve iç kitaplık bildirimlerini okur, Fabric Loader 0.20.1 ModResolver ile istemci tarafındaki sürüm koşullarını sınar. Minecraft veya mod sınıfları çalıştırılmaz. Yükleyicinin dahili test arayüzleri değişirse test kodu da gözden geçirilmelidir.

## 3.1.0 değişiklikleri

- display.go, seçili VXT oyun klasöründe ilk geçiş ve yedeklemeyi yönetir. Başlatıcı açık bir oyun algıladığında dosyayı oyun kapanana dek düzenlemez. Ortak .minecraft dizinine görüntü ayarı yazılmaz.
- activity.go, yerel oyun geçmişi ile oyun.log dosyasının son bölümündeki bazı bilinen hata iletilerini işler.
- app.go içindeki launchChoices, tek oturumluk seçimi kalıcı tercihlerden ayırır.
- display_test.go, ölçek geçişleri ve yedeklerin yanı sıra etkinlik ve tek kullanımlık mod davranışlarını kontrol eder.
- bridge_test.go, arayüz testi için geçici dizinde çalışan bir yardımcıdır. Derlenen EXE’de yer almaz. Gerçek oyun, dış bağlantılar ve masaüstü kısayolları bu testte çalıştırılmaz.

## Yayın

Site arşivinde sadece index.html ve VXT-Client-3.1.0.exe bulunur. Yeni bir derleme oluşturursan index.html içindeki SITE_CONFIG.client dosya adını, boyutunu, sürümünü ve SHA-256 değerini yeni EXE’ye göre kontrol et. Gerekirse önizlemeleri ve sayfadaki sürüm metinlerini de güncelle. İmza eklenirse imzalı dosyanın boyut ve SHA-256 değeri kullanılmalı. Bu dağıtımın EXE’si imzasızdır.

~~~powershell
(Get-Item .\VXT-Client-3.1.0.exe).Length
(Get-FileHash .\VXT-Client-3.1.0.exe -Algorithm SHA256).Hash
~~~
