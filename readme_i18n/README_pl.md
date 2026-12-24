<p align="center">
  <img src="https://raw.githubusercontent.com/home-server-project/justvoxel/main/docs/images/justvoxel-logo.png" width="260" alt="JustVoxel">
</p>

<p align="center">
  <a href="../README.md">English</a> •
  <a href="README_fr-CA.md">Français (Canada)</a> •
  <a href="README_fr-FR.md">Français (France)</a> •
  <a href="README_de.md">Deutsch</a> •
  <a href="README_pl.md">Polski</a> •
  <a href="README_pt-BR.md">Português (Brasil)</a> •
  <a href="README_es-419.md">Español (Latinoamérica)</a> •
  <a href="README_es-ES.md">Español (España)</a> •
  <a href="README_it.md">Italiano</a> •
  <a href="README_nl.md">Nederlands</a> •
  <a href="README_sv.md">Svenska</a> •
  <a href="README_nb.md">Norsk Bokmål</a> •
  <a href="README_da.md">Dansk</a> •
  <a href="README_tr.md">Türkçe</a> •
  <a href="README_id.md">Bahasa Indonesia</a> •
  <a href="README_uk.md">Українська</a> •
  <a href="README_ru.md">Русский</a> •
  <a href="README_zh-Hans.md">简体中文</a> •
  <a href="README_zh-Hant.md">繁體中文</a> •
  <a href="README_ja.md">日本語</a> •
  <a href="README_ko.md">한국어</a>
</p>

<!-- justvoxel-translation-notice -->

> **Informacja o tłumaczeniu:** To tłumaczenie JustVoxel powstało na podstawie źródłowego tekstu angielskiego z pomocą AI. Jeśli zauważysz nieścisłość albo niejasne lub nienaturalne sformułowanie, zaproponuj poprawkę przez [zgłoszenie na platformie GitHub](https://github.com/home-server-project/justvoxel/issues) lub [propozycję zmiany (pull request)](https://github.com/home-server-project/justvoxel/pulls).

<p align="center">
  <strong>Twoje serwery Minecraft. Własny sprzęt, wynajęty serwer dedykowany lub maszyna wirtualna u dostawcy hostingu. Jedno centrum sterowania.</strong>
</p>

<p align="center">
  Kompletny system do samodzielnego hostowania serwerów Minecraft dla osób, które chcą prowadzić serwer gry bez konieczności administrowania systemem operacyjnym.
</p>

<p align="center">
  <a href="https://github.com/home-server-project/justvoxel/actions/workflows/build.yml">
    <img src="https://github.com/home-server-project/justvoxel/actions/workflows/build.yml/badge.svg?branch=main" alt="Stable">
  </a>
  <a href="https://github.com/home-server-project/justvoxel/actions/workflows/product-testing.yml">
    <img src="https://github.com/home-server-project/justvoxel/actions/workflows/product-testing.yml/badge.svg?branch=testing" alt="Testing">
  </a>
  <a href="https://github.com/home-server-project/justvoxel/actions/workflows/github-code-scanning/codeql">
    <img src="https://github.com/home-server-project/justvoxel/actions/workflows/github-code-scanning/codeql/badge.svg?branch=main" alt="CodeQL">
  </a>
  <a href="https://github.com/home-server-project/justvoxel/blob/main/LICENSE">
    <img src="https://img.shields.io/github/license/home-server-project/justvoxel" alt="Apache 2.0">
  </a>
  <a href="https://github.com/home-server-project/justvoxel">
    <img src="https://img.shields.io/badge/platform-Linux-FCC624?logo=linux&amp;logoColor=black" alt="Linux">
  </a>
</p>

<p align="center">
  <a href="#-instalacja-justvoxel">Instalacja</a> •
  <a href="#-prostszy-hosting-serwerów-minecraft">Funkcje</a> •
  <a href="../docs/INSTALLER.md">Dokumentacja</a>
</p>

<p align="center">
  <img src="../docs/images/justvoxel-showcase.webp" width="100%" alt="Widok centrum sterowania JustVoxel">
</p>

<details>
  <summary><strong>📸 Zaprojektowany z myślą o łatwej administracji. — Rzeczywiste zrzuty ekranu z JustVoxel, od konfiguracji po zaawansowaną administrację.</strong></summary>

  <table>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/control-center.webp"><img src="../docs/images/screenshots/control-center.webp" alt="Obszar roboczy JustVoxel przypominający pulpit, z centrum sterowania na tle wokselowego krajobrazu" width="100%"></a><br><sub><strong>Centrum sterowania</strong></sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/minecraft-servers.webp"><img src="../docs/images/screenshots/minecraft-servers.webp" alt="Jedenaście działających serwerów Minecraft z informacjami o pamięci, portach gry i opcjach uruchamiania i zatrzymywania" width="100%"></a><br><sub><strong>Serwery Minecraft</strong> — Niezależne serwery działające w jednym systemie.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/plugins-mods.webp"><img src="../docs/images/screenshots/plugins-mods.webp" alt="Wyszukiwarka wtyczek i modów JustVoxel z filtrami dostawców i informacjami o zgodności" width="100%"></a><br><sub><strong>Wtyczki i mody</strong> — Przeglądaj obsługiwanych dostawców i zgodne wersje.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/simple-setup.webp"><img src="../docs/images/screenshots/simple-setup.webp" alt="Wybór prostej lub zaawansowanej konfiguracji przy tworzeniu serwera Minecraft" width="100%"></a><br><sub><strong>Prosta konfiguracja</strong> — Zacznij od zalecanych ustawień domyślnych.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/advanced-setup.webp"><img src="../docs/images/screenshots/advanced-setup.webp" alt="Kreator zaawansowanej konfiguracji Minecrafta z wyborem oprogramowania serwera" width="100%"></a><br><sub><strong>Zaawansowana konfiguracja</strong> — Wybierz oprogramowanie, zasoby, pamięć masową i inne opcje.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/server-migration.webp"><img src="../docs/images/screenshots/server-migration.webp" alt="Widok migracji z obsługiwanymi opcjami konwersji oprogramowania serwera" width="100%"></a><br><sub><strong>Migracja serwera</strong> — Sprawdź zgodne zmiany oprogramowania i możliwości klonowania.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/storage-network.webp"><img src="../docs/images/screenshots/storage-network.webp" alt="Przenośne okna pamięci masowej, aktualizacji systemu i konfiguracji sieci Minecraft, z ukrytymi szczegółami wdrożenia" width="100%"></a><br><sub><strong>System i sieć Minecraft</strong> — Zarządzaj pamięcią masową, aktualizacjami i członkostwem w sieci.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/remote-access.webp"><img src="../docs/images/screenshots/remote-access.webp" alt="Dostawcy dostępu zdalnego, integracje komunikatorów i kondycja systemu, z ukrytymi szczegółami wdrożenia" width="100%"></a><br><sub><strong>Dostęp zdalny i integracje</strong> — Sieć, boty i stan systemu w jednym obszarze roboczym.</sub></td>
    </tr>
  </table>

  <p align="center"><sub>Zrzuty pochodzą z wdrożenia demonstracyjnego. Część szczegółów tego wdrożenia została ukryta.</sub></p>
</details>

JustVoxel to system przeznaczony do prowadzenia własnych serwerów Minecraft. Zainstaluj go na zgodnym komputerze stacjonarnym, laptopie, serwerze fizycznym, maszynie wirtualnej lub u dostawcy hostingu, który pozwala uruchomić własny obraz systemu operacyjnego. Potem możesz zarządzać serwerami Minecraft z przeglądarki.

Nie musisz utrzymywać zestawu skryptów ani instalować osobnego panelu do zarządzania serwerami Minecraft.

Masz stary laptop lub komputer stacjonarny? **Dzięki JustVoxel HWS sprzęt, który leży w szufladzie, może stać się dedykowanym serwerem Minecraft.** Na obsługiwanych laptopach można wyłączyć usypianie po zamknięciu pokrywy, aby serwer nadal działał. Można też wygasić ekran lokalnej konsoli od razu lub po krótkiej zwłoce.

## ❤️ Z myślą o rodzinie. Dostępny dla wszystkich.

**JustVoxel jest darmowy, ma otwarty kod źródłowy i pozostanie darmowy.** Nie ma subskrypcji, płatnych edycji ani funkcji dostępnych za opłatą.

JustVoxel zaczął się jako projekt hobbystyczny, kiedy chciałem uruchomić dla mojego dziecka dedykowany serwer Minecraft. Z czasem powstał kompletny system do prowadzenia serwerów Minecraft, którym postanowiłem podzielić się ze wszystkimi.

Rozwój obejmuje testy automatyczne, liczne testy ręczne i codzienne użytkowanie na moim własnym sprzęcie. To osobisty projekt, którym zajmuję się w wolnym czasie.

Cel jest prosty: rodziny, znajomi i społeczności mają móc samodzielnie prowadzić serwery Minecraft bez niepotrzebnych komplikacji i regularnych opłat za oprogramowanie.

## ✨ Prostszy hosting serwerów Minecraft

JustVoxel łączy zarządzanie serwerami Minecraft i systemem operacyjnym, na którym działają.

- 🎮 **Wiele serwerów Minecraft** — uruchamiaj niezależnie różne światy i typy serwerów na jednym urządzeniu.
- 🖥️ **Centrum sterowania w przeglądarce** — zarządzaj serwerami z komputera, tabletu lub telefonu.
- 🧩 **Wtyczki i mody** — wyszukuj zgodne dodatki u obsługiwanych dostawców i zarządzaj nimi.
- 💾 **Kopie zapasowe i przywracanie** — chroń dane każdego serwera, tworząc kopie ręcznie lub według harmonogramu.
- 🌐 **Dostęp zdalny** — wybierz jedno z czterech zintegrowanych rozwiązań do prywatnego dostępu lub tunelowania połączeń z grą.
- 🤖 **AI i automatyzacja** — podłącz zgodnych asystentów AI i aplikacje przez MCP i REST.
- 💬 **Telegram i Discord** — opcjonalnie korzystaj ze sterowania przez boty, powiadomień i funkcji dla społeczności.
- 🛡️ **Zarządzanie systemem** — konfiguruj sieć i pamięć masową, zarządzaj aktualizacjami, sprawdzaj stan systemu i dzienniki oraz korzystaj z obsługiwanych funkcji zasilania bez nauki poleceń Linuksa.

JustVoxel powstał z myślą o rodzinach, grupach znajomych, małych społecznościach Minecraft i osobach, które wolą mieć własny serwer zamiast wynajmować tradycyjny hosting Minecraft z panelem zarządzania.

## 🖥️ Jeden system, dwie edycje

### JustVoxel VM

Do maszyn wirtualnych i środowisk hostingowych, takich jak:

- Proxmox
- KVM / libvirt
- VMware
- Hyper-V
- VirtualBox
- hostowane maszyny wirtualne lub serwery VPS, na których można uruchomić własny zgodny obraz systemu operacyjnego

Edycja VM zawiera kompletny system serwerowy Minecraft bez pakietów do obsługi sprzętu fizycznego, które są zbędne w maszynie wirtualnej.

### JustVoxel HWS

Do instalacji bezpośrednio na sprzęcie, na przykład na:

- starym laptopie
- komputerze stacjonarnym przeznaczonym do nowego zastosowania
- minikomputerze PC
- domowym serwerze
- wynajętym serwerze fizycznym, jeśli dostawca pozwala używać własnych nośników instalacyjnych

Edycja HWS dodaje obsługę sprzętu fizycznego, w tym integrację z zasilaczami UPS przez NUT, narzędzia SMART i NVMe, obsługę czujników, funkcje sterowania firmware/UEFI, oprogramowanie układowe urządzeń, diagnostykę sprzętu oraz ustawienia ekranu i pokrywy laptopa.

Obie edycje mają to samo centrum sterowania JustVoxel, interfejs Management API, funkcje obsługi serwerów Minecraft, model przechowywania danych, kopie zapasowe, obsługę sieci i sposób aktualizacji.

[Poznaj możliwości edycji VM i HWS](../docs/VARIANTS.md)

## ⚙️ Wymagania systemowe

JustVoxel zaprojektowano z myślą o różnych systemach, od komputerów stacjonarnych, laptopów i mini-PC, którym nadano nowe zastosowanie, po serwery dedykowane i maszyny wirtualne.

Ilość potrzebnych zasobów zależy od edycji Minecrafta, rozmiaru świata, liczby aktywnych graczy, wtyczek, modów, zasięgu renderowania i liczby uruchomionych jednocześnie serwerów Minecraft.

Ilość potrzebnego miejsca zależy od rozmiaru światów, zainstalowanych modów i wtyczek, liczby instancji Minecrafta, czasu przechowywania kopii zapasowych i aktualizacji systemu operacyjnego. Dla danych Minecrafta i kopii zapasowych można osobno skonfigurować dodatkowe miejsce na dysku.

| Element | Zalecana konfiguracja na początek |
| --- | --- |
| Architektura | x86-64 |
| Tryb rozruchu | UEFI |
| Procesor | 4 wątki procesora lub 4 vCPU |
| Pamięć RAM | 8 GiB na początek, zalecane 12–16 GiB dla większego zapasu |
| Miejsce na dysku (VM/HWS) | 32 GiB lub więcej, zalecany dysk SSD/NVMe |
| Sieć | Dostęp do Internetu do instalacji i aktualizacji |

To ogólne zalecenia, a nie ścisłe wymagania minimalne. Mały świat Minecrafta z kilkoma graczami może działać przy 4 GiB RAM, ale płynna rozgrywka nie jest gwarantowana. Większe światy, serwery z wieloma modami, większa liczba graczy i kilka instancji Minecrafta uruchomionych jednocześnie mogą wymagać znacznie więcej zasobów.

Zobacz [przewodnik po instalacji](../docs/INSTALLER.md).

### 🖥️ Na moim własnym serwerze

Używam JustVoxel także na własnym dedykowanym serwerze Minecraft, który działa na kompaktowym komputerze Dell Micro wykorzystanym ponownie.

Sprzęt:

- Dell Micro PC
- Intel Core i5-10400T, 6 rdzeni i 12 wątków
- 32 GiB RAM
- SSD NVMe 256 GB

Drogi sprzęt klasy biznesowej nie jest potrzebny. Używany komputer może doskonale sprawdzić się jako dedykowany serwer Minecraft, jeśli ma dość zasobów do przewidzianego zastosowania.

## 🚀 Instalacja JustVoxel

Jeden obraz instalacyjny ISO obsługuje obie edycje JustVoxel.

[⬇️ Pobierz obraz ISO JustVoxel x86_64](https://sourceforge.net/projects/justvoxel/files/JustVoxel-x86_64.iso/download)

**Utwórz rozruchowy pendrive:** Zapisz obraz ISO na pendrivie za pomocą [balenaEtcher](https://etcher.balena.io/), [Rufus](https://rufus.ie/en/), [Ventoy](https://www.ventoy.net/en/index.html), [Fedora Media Writer](https://fedoraproject.org/workstation/download/) lub innego narzędzia obsługującego bezpośredni zapis obrazów dysku. W Linuksie i innych systemach uniksopodobnych działa również tradycyjna metoda z użyciem `dd`. Bezpośredni zapis obrazu na pendrivie usuwa całą jego zawartość.

Wybierz edycję odpowiednią dla swojego środowiska:

- **JustVoxel VM** do maszyn wirtualnych, w tym zgodnych maszyn wirtualnych u dostawców hostingu
- **JustVoxel HWS** do komputerów stacjonarnych, laptopów, minikomputerów PC, fizycznych serwerów domowych i zgodnych serwerów fizycznych u dostawców hostingu

[Instrukcja instalacji](../docs/INSTALLER.md) opisuje instalację, przygotowanie dysku i pierwsze logowanie.

## 🔒 Bezpieczne wdrożenie

**Prywatny dostęp administracyjny.** JustVoxel zaprojektowano do administrowania przez zaufane sieci lokalne lub prywatne. Lokalny ruch HTTP nie jest szyfrowany. **Nigdy nie udostępniaj domyślnego portu HTTP interfejsu WWW (TCP 8099) bezpośrednio w publicznym Internecie.** Do zdalnego administrowania używaj szyfrowanej sieci prywatnej, takiej jak Tailscale lub NetBird, i ogranicz dostęp do uprawnionych użytkowników i zaufanych urządzeń.

**Publiczny dostęp do Minecrafta.** Udostępniaj tylko porty gry Minecraft potrzebne graczom lub użyj tunelu przeznaczonego do ruchu gry, takiego jak Playit.gg. Dostęp administracyjny do systemu powinien pozostać prywatny.

Włączaj opcjonalne integracje tylko wtedy, gdy ich potrzebujesz, i przyznawaj każdemu użytkownikowi lub integracji wyłącznie niezbędne uprawnienia. Aktualizuj JustVoxel i komponenty Minecrafta.

Aby lepiej chronić dane, skonfiguruj JustVoxel tak, aby zapisywał kopie zapasowe na osobnym urządzeniu, na przykład na dodatkowym dysku, nośniku USB lub w udziale sieciowym SMB/NFS. Regularnie sprawdzaj, czy możesz przywrócić kopie zapasowe.

Zobacz [politykę bezpieczeństwa](../SECURITY.md), [przewodnik po interfejsie WWW](../docs/WEBUI.md) i [przewodnik po sieci](../docs/NETWORKING.md).

## 🏠 Przede wszystkim Minecraft, ale nie tylko

JustVoxel powstał i jest wspierany przede wszystkim jako system do prowadzenia serwerów Minecraft. U jego podstaw nadal działa standardowy **serwer AlmaLinux OS 10 bootc z narzędziami Podman, Quadlet, systemd, SSH, NetworkManager i typowymi narzędziami administracyjnymi Linuksa**.

Zaawansowani użytkownicy mogą wykorzystać tę samą maszynę jako serwer domowy o szerszym zastosowaniu i uruchamiać dodatkowe kontenery obok serwerów Minecraft.

Przykładowe usługi, które można wdrożyć ręcznie:

- **Jellyfin** lub **Plex** do multimediów
- **Vaultwarden** do zarządzania hasłami
- **Immich** do zarządzania zdjęciami i filmami
- **Home Assistant Container** do automatyki domowej
- **Nextcloud** do przechowywania plików i współpracy
- **Syncthing** lub **Navidrome**
- **OpenClaw** jako samodzielnie hostowany agent AI lub brama AI

**Centrum sterowania JustVoxel nie zarządza tymi aplikacjami**. Za ich kontenery Podman, jednostki Quadlet, przestrzeń dyskową, porty, aktualizacje, kopie zapasowe, konfigurację odwrotnego proxy i spełnienie wymagań poszczególnych aplikacji odpowiada administrator.

Podział obowiązków jest celowo prosty: JustVoxel zarządza systemem serwerowym Minecraft, a do innych zastosowań zaawansowani użytkownicy mogą korzystać ze standardowych narzędzi Podman i Quadlet.

Również podczas prac konserwacyjnych JustVoxel traktuje niezwiązane z grą kontenery jako usługi administratora, odrębne od zasobów Minecraft. Operacje takie jak **Start Over** w sekcji Minecraft nie usuwają niezwiązanych z grą kontenerów Podman.

Maszyna z JustVoxel może więc służyć przede wszystkim do hostowania serwerów Minecraft, a w razie potrzeby pełnić też funkcję zwykłego serwera domowego z usługami w kontenerach.

## 🎮 Stwórz własny serwer Minecraft

JustVoxel może jednocześnie uruchamiać kilka niezależnych serwerów Minecraft, jeśli maszyna ma wystarczająco dużo pamięci i wolnych portów.

Każdy serwer ma własny identyfikator, konfigurację, środowisko uruchomieniowe, porty, dane, kopie zapasowe, funkcje sterowania jego pracą oraz informacje o stanie.

### Obecnie obsługiwane oprogramowanie serwerowe

| Oprogramowanie serwera | Rodzaj dodatków | Zarządzana rozgrywka międzyplatformowa Java → Bedrock |
| --- | --- | --- |
| **Paper** | Wtyczki | ✅ |
| **Purpur** | Wtyczki | ✅ |
| **Spigot** | Wtyczki | ✅ |
| **Pufferfish** | Wtyczki | ✅ |
| **Leaf** | Wtyczki | ✅ |
| **Fabric** | Mody | ✅ Po potwierdzeniu zgodności konkretnej konfiguracji |
| **NeoForge** | Mody | ✅ Po potwierdzeniu zgodności konkretnej konfiguracji |
| **Forge** | Mody | Tylko Java |
| **Quilt** | Mody | Tylko Java |
| **Vanilla Java** | Bez wtyczek i modów | Tylko Java |
| **Native Bedrock** | Natywny serwer Bedrock | Natywne klienty Bedrock |

Wybierz **konfigurację prostą (Simple Setup)**, aby krok po kroku utworzyć pierwszy serwer. **Konfiguracja zaawansowana (Advanced Setup)** daje większą kontrolę nad pamięcią, portami, lokalizacją danych, kopiami zapasowymi, zasadami wyboru wersji i obsługą zgodnej rozgrywki międzyplatformowej.

JustVoxel sprawdza dostępność funkcji dla wybranego oprogramowania serwerowego. Nie zakłada, że każda funkcja działa na każdym serwerze.

[Szczegóły dotyczące oprogramowania serwerowego i zgodności](../docs/server-software.md)

## 🧩 Wtyczki i mody

Dla wybranego serwera otwórz **Minecraft → Wtyczki i mody**.

W zależności od typu serwera JustVoxel może korzystać z następujących katalogów:

- [Modrinth](https://modrinth.com/)
- [Hangar](https://hangar.papermc.io/)
- [CurseForge](https://www.curseforge.com/minecraft) po skonfigurowaniu własnego klucza API

Przy instalowaniu obsługiwanych dodatków JustVoxel sprawdza zgodność, weryfikuje pobrane pliki, tworzy kopie zapasowe przy zatrzymanym serwerze, sprawdza ponowne uruchomienie, śledzi przynależność plików i stosuje zabezpieczenia umożliwiające odzyskiwanie.

Serwery z rodziny Paper mogą korzystać z katalogów wtyczek. Fabric, Forge, NeoForge i Quilt korzystają z katalogów modów ze ścisłą weryfikacją programu ładującego mody i wersji Minecraft. Dla serwerów Vanilla Java i natywnych serwerów Bedrock katalog wtyczek i modów celowo nie jest dostępny.

[Więcej o wtyczkach i modach](../docs/plugin-workspace.md)

## 🌐 Opcjonalna sieć Minecraft Network

Możesz prowadzić kilka niezależnych serwerów. **Nie** wymagają one serwera proxy.

Jeśli chcesz udostępniać kilka zgodnych serwerów pod jednym publicznym adresem, JustVoxel oferuje również opcjonalną funkcję **Minecraft Network** opartą na Velocity.

W centrum sterowania możesz wybrać obsługiwane serwery zaplecza, skonfigurować publiczne porty Java i Bedrock, zarządzać wirtualnym lobby i wiadomością powitalną oraz decydować, które serwery należą do sieci.

Paper, Purpur, Pufferfish i Leaf są obsługiwane jako serwery zaplecza Minecraft Network. Serwery Fabric/Quilt i Forge/NeoForge również mogą dołączyć, jeśli JustVoxel potwierdzi wymaganą zgodność z proxy. Spigot, Vanilla i natywny Bedrock działają samodzielnie.

[Więcej o Minecraft Network](../docs/minecraft-network.md)

## 🖥️ Poznaj centrum sterowania

JustVoxel skupia się na zadaniach związanych z obsługą serwera. Znajomość wewnętrznych mechanizmów Linuksa nie jest potrzebna.

### Serwery Minecraft

Twórz serwery i zarządzaj nimi. Możesz je uruchamiać i zatrzymywać, sprawdzać ich stan i listę graczy, zmieniać obsługiwane ustawienia oraz korzystać z narzędzi dla poszczególnych serwerów.

### Wtyczki i mody

Wyszukuj zgodne dodatki, przeglądaj zainstalowane wtyczki i mody oraz zarządzaj obsługiwanymi dodatkami. Jeśli zmiana wymaga interwencji, znajdziesz tu informacje o odzyskiwaniu.

### Kopie zapasowe i pamięć masowa

Twórz kopie zapasowe, przeglądaj ich historię, przywracaj komplet danych serwera i konfiguruj miejsca zapisu kopii. Możesz też importować i eksportować serwery oraz zarządzać obsługiwaną pamięcią masową.

### Sieć

Zarządzaj połączeniami Ethernet i Wi-Fi oraz dostępem zdalnym. Korzystaj z narzędzi do **diagnozowania problemów z połączeniem**. Zmiany, które mogą przerwać połączenie, są chronione mechanizmem wycofywania, dzięki czemu błędna zmiana adresu IP lub ustawień Wi-Fi nie musi oznaczać trwałej utraty dostępu.

### System

Sprawdzaj stan systemu, wykorzystanie zasobów, dzienniki i aktualizacje systemu operacyjnego. Masz też dostęp do ustawień użytkowników i bezpieczeństwa, obsługiwanych operacji zasilania oraz funkcji sprzętowych dostępnych tylko w edycji HWS.

### Połączenia AI i API

Podłącz obsługiwane aplikacje AI, klientów MCP, automatyzację przez REST, Telegram i Discord bez tworzenia osobnego systemu zarządzania.

Wolisz terminal? JustVoxel zawiera też **mjust**, interaktywny terminalowy interfejs administracyjny korzystający z tych samych zabezpieczeń.

[Dokumentacja WebUI](../docs/WEBUI.md) · [Przewodnik po mjust](../docs/MJUST.md)

## 🌐 Wybierz, jak znajomi połączą się z serwerem

JustVoxel udostępnia obecnie cztery rozwiązania w sekcji **Sieć → Dostęp zdalny**.

Integracja wykracza poza dołączenie pakietów do obrazu. W zależności od usługi JustVoxel umożliwia sprawdzanie stanu, włączanie i wyłączanie integracji oraz jej konfigurację.

| Rozwiązanie | Kiedy się sprawdzi | Co oferuje |
| --- | --- | --- |
| **[Tailscale](https://tailscale.com/)** | Prywatne serwery dla znajomych i rodziny | Prywatna sieć typu mesh między zatwierdzonymi urządzeniami |
| **[NetBird](https://netbird.io/)** | Prywatne sieci z zarządzaniem dostępem | Prywatna sieć z kontrolą kont i zasad dostępu |
| **[Playit.gg](https://playit.gg/)** | Publiczny dostęp do serwera Minecraft bez typowego przekierowania portów na routerze | Publiczne tunele do gry i adresy połączeń |
| **[NordVPN Meshnet](https://meshnet.nordvpn.com/)** | Prywatne połączenia między urządzeniami użytkowników NordVPN | Łączność przez Meshnet bez używania JustVoxel jako klienta komercyjnej usługi VPN |

### Które rozwiązanie wybrać?

**🎮 Chcesz, aby znajomi dołączali bez instalowania klienta prywatnej sieci VPN?**  
Zacznij od **Playit.gg**. Gracze mogą korzystać z publicznego adresu skonfigurowanego tunelu do gry.

**🔒 Chcesz mieć prywatny serwer dla zaufanych urządzeń?**  
Rozważ **Tailscale** lub **NetBird**.

**🌍 Korzystasz już z NordVPN Meshnet?**  
JustVoxel może zarządzać integracją z Meshnet. Jest to funkcja odrębna od łączenia urządzenia ze standardowym komercyjnym serwerem wyjściowym NordVPN.

Kontami, zasadami w chmurze i konfiguracją tuneli nadal zarządza się po stronie dostawcy. JustVoxel odpowiada za obsługiwane funkcje integracji po stronie urządzenia.

Można korzystać równocześnie z kilku rozwiązań VPN lub mesh, ale trasy sieciowe, ustawienia DNS lub reguły zapory mogą ze sobą kolidować.

[Przewodnik po sieci i dostępie zdalnym](../docs/NETWORKING.md)

## 🤖 AI, MCP, REST i automatyzacja

Chcesz zapytać asystenta AI o stan serwera, podłączyć automatykę domową lub opracować własny sposób sterowania?

JustVoxel udostępnia wbudowane **interfejsy MCP i REST** w sekcji **Połączenia AI i API**.

Podczas konfiguracji możesz wybrać zgodną aplikację lub typ połączenia, na przykład:

- **OpenAI — ChatGPT i Codex**
- **Claude**
- **Grok**
- **Gemini**
- **GitHub Copilot**
- **Inna aplikacja AI / MCP**
- **Automatyzacja / REST API**

Ty decydujesz, do czego ma dostęp każde połączenie.

Zakres uprawnień obejmuje **poziom 1 — tylko do odczytu**, funkcje zarządzania serwerami, a także zaawansowane sterowanie systemem, które wymaga wyraźnej zgody. Dostęp danego połączenia można również ograniczyć do wybranych serwerów Minecraft.

JustVoxel nie potrzebuje klucza API modelu AI do samego udostępnienia interfejsu MCP lub REST. Możliwość połączenia po stronie klienta zależy od aplikacji, możliwości konta lub subskrypcji oraz dostępu do sieci.

Brama AI/API jest domyślnie wyłączona. Aby z niej korzystać, trzeba ją włączyć.

[Więcej o połączeniach AI i API](../docs/AI-API-CONNECTIONS.md)

## 💬 Telegram i Discord

JustVoxel oferuje opcjonalne, wbudowane integracje z usługami Telegram i Discord. Korzystają z tego samego centralnego mechanizmu zarządzania co WebUI.

### Telegram

Dedykowany bot na Telegramie może udostępniać:

- informacje o stanie urządzenia i serwerów Minecraft
- wybór serwera i informacje o graczach
- uruchamianie, zatrzymywanie i ponowne uruchamianie serwera przez użytkowników upoważnionych do zarządzania
- ręczne tworzenie kopii zapasowych
- przegląd aktualizacji Minecraft i kontenerów
- informacje o aktualizacjach systemu operacyjnego
- kontrolowane ponowne uruchamianie urządzenia
- opcjonalne powiadomienia o stanie serwera, wynikach tworzenia kopii zapasowych i dostępnych aktualizacjach

Integracja z Telegramem ma własne uprawnienia **Tylko do odczytu** i **Zarządzanie serwerem** i nie wymaga modelu AI.

[Konfiguracja Telegrama i uprawnień](../docs/TELEGRAM.md)

### Discord

Discord może służyć zarówno społeczności graczy Minecraft, jak i administratorom serwera.

Członkowie społeczności na wskazanym i powiązanym serwerze Discord mogą sprawdzać podstawowe informacje o stanie serwera i prosić o dostęp do gry bez automatycznego uzyskiwania uprawnień administracyjnych.

Zatwierdzeni administratorzy integracji JustVoxel z Discordem mogą uruchamiać, zatrzymywać i ponownie uruchamiać serwery, ręcznie tworzyć kopie zapasowe, przeglądać aktualizacje, zarządzać Minecraft Network i wykonywać dodatkowe zaawansowane operacje.

Członkostwo na serwerze Discord, wpis na liście graczy dopuszczonych do serwera Minecraft i uprawnienia administracyjne JustVoxel są od siebie niezależne.

[Konfiguracja Discorda, dostęp społeczności i administracja](../docs/DISCORD.md)

## 💾 Kopie zapasowe, przywracanie, pamięć masowa i migracja

Dane serwerów Minecraft są ważniejsze od obrazu systemu.

JustVoxel przechowuje dane Minecraft i kopie zapasowe poza niezmiennym obrazem zainstalowanego systemu operacyjnego. Miejsca zapisu danych i kopii wybiera się niezależnie.

Obsługiwane miejsca przechowywania danych to:

- system plików systemu operacyjnego
- dedykowane dyski wewnętrzne
- pamięć masowa USB
- istniejące lokalne partycje lub systemy plików
- nowe partycje tworzone z miejsca, które już jest nieprzydzielone
- NFS
- SMB/CIFS

Dla każdego serwera można tworzyć kopie zapasowe automatycznie i ręcznie. Przywrócenie kopii zastępuje wszystkie trwałe dane wybranego serwera. Jego tożsamość w JustVoxel i konfiguracja w systemie pozostają zachowane.

Do przenoszenia serwerów między maszynami lub odtwarzania ich po ponownej instalacji JustVoxel udostępnia też procedury **eksportu, importu i odzyskiwania** z etapem weryfikacji.

[Pamięć masowa](../docs/STORAGE.md) · [Przywracanie](../docs/RESTORE.md) · [Migracja](../docs/MIGRATION.md)

## 🛡️ Bezpieczniejsze wprowadzanie zmian

JustVoxel to więcej niż atrakcyjna strona, która uruchamia dowolne polecenia powłoki.

Obsługiwane operacje korzystają z zabezpieczeń na poziomie całego urządzenia, takich jak:

- sprawdzanie obecności graczy przed operacjami, które mogą przerwać grę
- przegląd zmian przed ich zastosowaniem
- tworzenie kopii przy zatrzymanym serwerze, gdy zmiana wymaga możliwości odzyskania danych
- jednoznaczna identyfikacja serwerów, która zapobiega przypadkowemu zastąpieniu jednego serwera innym
- weryfikacja ponownego uruchomienia i działania serwera
- trwały zapis stanu operacji i odzyskiwania
- możliwość wycofania obsługiwanych operacji
- punkty kontrolne NetworkManager przy ryzykownych zmianach ustawień sieci
- osobne procedury aktualizacji Minecraft i systemu operacyjnego

Interfejs WebUI dostępny w przeglądarce działa bez podwyższonych uprawnień. Zmiany wymagające takich uprawnień przechodzą przez lokalny JustVoxel Management Agent i jego API z określonym zestawem operacji. Przeglądarka nie ma dostępu do powłoki użytkownika root.

## 🔄 Aktualizacje systemu niezależne od aktualizacji Minecraft

JustVoxel to system zarządzany za pomocą obrazów, oparty na Home Server Base 10 / AlmaLinux OS 10.

Aktualizacje systemu operacyjnego są obsługiwane niezależnie od wersji Minecraft oraz aktualizacji oprogramowania serwerowego, wtyczek, modów i kontenerów.

Aktualizacja urządzenia nie zmienia więc po cichu wersji Minecraft, a wprowadzenie zmian na serwerze gry nie wymaga przebudowy systemu operacyjnego hosta.

[Dokumentacja zarządzania systemem](../docs/SYSTEM.md)

## 📊 Jak JustVoxel wypada na tle innych projektów?

JustVoxel łączy system operacyjny i zarządzanie Minecraftem w jednym urządzeniu serwerowym zarządzanym poprzez obrazy systemu. MineOS Node również oferuje klasyczne urządzenie serwerowe TurnKey oparte na Debianie. Tabela obejmuje instalację zarówno urządzeń serwerowych, jak i aplikacji.

| Funkcja | JustVoxel | MineOS SvelteKit | Crafty Controller | MineOS Node |
| --- | :---: | :---: | :---: | :---: |
| Model wdrożenia | ⭐ Niezmienny system operacyjny urządzenia serwerowego | Docker / Compose | Docker, Linux, Windows, macOS | Node.js, Docker, TurnKey Linux |
| Wiele serwerów Minecraft | ✅ | ✅ | ✅ | ✅ |
| Java i Bedrock | ✅ | ✅ | ✅ | 🟡 Java + obsługa starszych wersji PocketMine |
| Wyszukiwanie wtyczek i modów z pomocą kreatora | ✅ Modrinth, Hangar, CurseForge | ✅ Modrinth, CurseForge | — | — |
| Zintegrowane zarządzanie serwerami proxy Minecraft | ✅ Velocity | ✅ Velocity, BungeeCord | — | 🟡 Obsługa BungeeCord |
| Kopie zapasowe i przywracanie | ✅ | ✅ | ✅ | ✅ |
| Ogólne planowanie zadań | 🟡 Zaplanowane kopie zapasowe | ✅ | ✅ | ✅ |
| Zarządzanie siecią i pamięcią masową hosta | ⭐ | — | — | — |
| Zintegrowany dostęp prywatny i tunele do gier | ⭐ 4 dostawców | — | — | — |
| Zarządzanie przekierowaniem portów na routerze | ⭐ MikroTik RouterOS | — | — | — |
| Zarządzanie zasilaczem UPS i ochrona zasilania | ⭐ NUT | — | — | — |
| Wbudowane interaktywne boty w komunikatorach | ⭐ Telegram, Discord | 🟡 Powiadomienia Discord za pomocą webhooków | 🟡 Powiadomienia za pomocą webhooków | — |
| Brama dla AI i automatyzacji (MCP + REST) | ⭐ | — | — | — |
| Obsługa pokrywy i ekranu laptopa | ✅ HWS | — | — | — |
| Aktualizacje niezmiennego systemu operacyjnego hosta | ⭐ bootc | — | — | — |
| Interfejs administracyjny w terminalu | ✅ mjust | ✅ CLI/TUI | 🟡 Konsola serwera Minecraft | ✅ CLI |

⭐ wyróżniająca się funkcja &nbsp;•&nbsp; ✅ obsługiwane &nbsp;•&nbsp; 🟡 funkcja częściowa lub pokrewna &nbsp;•&nbsp; — brak potwierdzenia w przejrzanej głównej dokumentacji projektu

**Ostatni przegląd porównania odbył się 6 grudnia 2026 r.** Porównanie opiera się na oficjalnej dokumentacji i repozytoriach projektów. Nie obejmuje praktycznych testów porównawczych. Narzędzia zewnętrzne mogą zapewniać dodatkowe funkcje.

MineOS SvelteKit, Crafty Controller i MineOS Node umożliwiają ogólne planowanie zadań. JustVoxel obecnie obsługuje harmonogram kopii zapasowych, a szersze planowanie uwzględnia w [planie rozwoju](../docs/ROADMAP.md#scheduling).

Sprawdzone źródła oficjalne

- [MineOS SvelteKit](https://github.com/freeman412/mineos-sveltekit) · [Wydania](https://github.com/freeman412/mineos-sveltekit/releases)
- [Crafty Controller](https://craftycontrol.com/) · [Kod źródłowy](https://gitlab.com/crafty-controller/crafty-4) · [Harmonogram zadań](https://docs.craftycontrol.com/pages/user-guide/task-scheduler/) · [Zarządzanie kopiami zapasowymi](https://docs.craftycontrol.com/pages/user-guide/backup-manager/) · [Webhooki](https://docs.craftycontrol.com/pages/user-guide/webhooks/) · [Instalacja w macOS](https://docs.craftycontrol.com/pages/getting-started/installation/macos/) · [Tworzenie serwera Minecraft](https://docs.craftycontrol.com/pages/user-guide/server-creation/minecraft/)
- [MineOS Node](https://github.com/hexparrot/mineos-node) · [Dokumentacja](https://github.com/hexparrot/mineos-node/blob/master/docs/README.md)

Jeśli któryś wpis jest nieścisły, nieaktualny lub niesprawiedliwy, otwórz zgłoszenie. Mile widziane są również poprawki, po których JustVoxel wypada gorzej.

## 📚 Dokumentacja

Szczegółowe przewodniki znajdziesz w [katalogu dokumentacji](../docs/).

Na początek zajrzyj do następujących przewodników:

- [WebUI](../docs/WEBUI.md)
- [Środowisko uruchomieniowe Minecraft](../docs/MINECRAFT_RUNTIME.md)
- [Oprogramowanie serwerowe](../docs/server-software.md)
- [Wtyczki i mody](../docs/plugin-workspace.md)
- [Minecraft Network](../docs/minecraft-network.md)
- [Sieć i dostęp zdalny](../docs/NETWORKING.md)
- [Połączenia AI i API](../docs/AI-API-CONNECTIONS.md)
- [Telegram](../docs/TELEGRAM.md)
- [Discord](../docs/DISCORD.md)
- [Pamięć masowa](../docs/STORAGE.md)
- [Przywracanie](../docs/RESTORE.md)
- [Migracja](../docs/MIGRATION.md)
- [Zarządzanie systemem](../docs/SYSTEM.md)
- [mjust](../docs/MJUST.md)

## 🛠️ Rozwój i udział w projekcie

JustVoxel to projekt o otwartym kodzie źródłowym, do którego każdy może wnieść swój wkład.

Niezależnie od tego, czy masz doświadczenie w tworzeniu oprogramowania, interesujesz się Linuksem, administrujesz serwerem Minecraft, czy korzystasz z narzędzi programistycznych wspomaganych przez AI, możesz na wiele sposobów pomóc w ulepszaniu JustVoxel.

Doceniamy zgłoszenia błędów, propozycje funkcji, ulepszenia dokumentacji, tłumaczenia, testowanie i zmiany w kodzie.

Zachęcamy do odpowiedzialnego korzystania z AI przy wnoszeniu wkładu w projekt. Od osób zaangażowanych oczekujemy przejrzenia własnych zmian, zrozumienia ich wpływu i przedstawienia odpowiednich wyników weryfikacji.

Informacje o architekturze, przebiegu prac, zasadach udziału w projekcie i procesie budowania obrazów znajdziesz w [przewodniku dla deweloperów](../README-DEV.md).

## ⛏️ Oprogramowanie Minecraft i umowa EULA

JustVoxel **nie zawiera** plików binarnych serwera Minecraft, oprogramowania serwerowego Mojang, gotowego świata ani uprzednio zaakceptowanej umowy licencyjnej Minecraft (EULA).

Podczas tworzenia serwera administrator akceptuje umowę EULA Minecraft, a JustVoxel przygotowuje wybrane, obsługiwane środowisko uruchomieniowe serwera.

Minecraft, oprogramowanie Mojang, Paper, Purpur, Spigot, Pufferfish, Leaf, Fabric, NeoForge, Forge, Quilt, wtyczki, mody i pozostałe składniki innych dostawców podlegają własnym licencjom i warunkom dystrybucji.

## 📄 Licencja

JustVoxel jest udostępniany na licencji **Apache-2.0**. Szczegóły zawiera plik [LICENSE](../LICENSE).

Informacje prawne dotyczące składników innych dostawców znajdują się w pliku [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md).
