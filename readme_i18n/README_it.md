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

> **Nota sulla traduzione:** Questa traduzione di JustVoxel è stata realizzata con l’aiuto dell’IA a partire dal testo originale inglese. Se trovi un passaggio impreciso, poco chiaro o poco naturale, proponi una correzione con una [segnalazione su GitHub](https://github.com/home-server-project/justvoxel/issues) o una [richiesta di modifica (pull request)](https://github.com/home-server-project/justvoxel/pulls).

<p align="center">
  <strong>I tuoi server Minecraft sul tuo hardware, su un server dedicato a noleggio o su una VM in hosting. Un unico Centro di controllo.</strong>
</p>

<p align="center">
  Un’appliance per ospitare i tuoi server Minecraft e gestirli senza dover amministrare anche il sistema operativo.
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
  <a href="#-installa-justvoxel">Installazione</a> •
  <a href="#-ospitare-minecraft-diventa-più-semplice">Funzionalità</a> •
  <a href="../docs/INSTALLER.md">Documentazione</a>
</p>

<p align="center">
  <img src="../docs/images/justvoxel-showcase.webp" width="100%" alt="Panoramica del Centro di controllo di JustVoxel">
</p>

<details>
  <summary><strong>📸 Progettato per semplificare la gestione. — Schermate reali di JustVoxel, dalla configurazione all’amministrazione avanzata.</strong></summary>

  <table>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/control-center.webp"><img src="../docs/images/screenshots/control-center.webp" alt="Area di lavoro JustVoxel in stile desktop con il Centro di controllo su uno sfondo con paesaggio voxel" width="100%"></a><br><sub><strong>Centro di controllo</strong></sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/minecraft-servers.webp"><img src="../docs/images/screenshots/minecraft-servers.webp" alt="Undici istanze di server Minecraft attive, con memoria, porte di gioco e comandi di avvio e arresto" width="100%"></a><br><sub><strong>Server Minecraft</strong> — Server indipendenti su un solo sistema.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/plugins-mods.webp"><img src="../docs/images/screenshots/plugins-mods.webp" alt="Area di ricerca di plugin e mod di JustVoxel con filtri per fornitore e informazioni sulla compatibilità" width="100%"></a><br><sub><strong>Plugin e mod</strong> — Esplora i fornitori supportati e le versioni compatibili.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/simple-setup.webp"><img src="../docs/images/screenshots/simple-setup.webp" alt="Scelta tra configurazione semplice e avanzata per creare un server Minecraft" width="100%"></a><br><sub><strong>Configurazione semplice</strong> — Inizia con le impostazioni consigliate.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/advanced-setup.webp"><img src="../docs/images/screenshots/advanced-setup.webp" alt="Procedura guidata avanzata di Minecraft con opzioni per il software server" width="100%"></a><br><sub><strong>Configurazione avanzata</strong> — Scegli software, risorse, archiviazione e altro.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/server-migration.webp"><img src="../docs/images/screenshots/server-migration.webp" alt="Area di migrazione con le conversioni del software server supportate" width="100%"></a><br><sub><strong>Migrazione dei server</strong> — Verifica i cambi di software e le clonazioni compatibili.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/storage-network.webp"><img src="../docs/images/screenshots/storage-network.webp" alt="Finestre mobili per archiviazione, aggiornamenti del sistema operativo e configurazione della rete Minecraft, con dettagli dell’installazione oscurati" width="100%"></a><br><sub><strong>Sistema e rete Minecraft</strong> — Gestisci archiviazione, aggiornamenti e appartenenza alla rete.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/remote-access.webp"><img src="../docs/images/screenshots/remote-access.webp" alt="Fornitori di accesso remoto, integrazioni di messaggistica e stato del sistema, con dettagli dell’installazione oscurati" width="100%"></a><br><sub><strong>Accesso remoto e integrazioni</strong> — Rete, bot e stato del sistema in un’unica area di lavoro.</sub></td>
    </tr>
  </table>

  <p align="center"><sub>Le schermate mostrano un’installazione dimostrativa. Alcuni dettagli specifici dell’installazione sono stati oscurati.</sub></p>
</details>

JustVoxel è un’appliance dedicata al self-hosting di server Minecraft. Installala su un PC, un portatile, un server fisico, una macchina virtuale o un servizio di hosting compatibile che ti permetta di usare una tua immagine del sistema operativo. Poi gestisci Minecraft dal browser.

Nessuna raccolta di script da mantenere. Nessun pannello separato da installare per gestire Minecraft.

Hai un vecchio portatile o PC? **Con JustVoxel HWS puoi riutilizzarlo come appliance dedicata a Minecraft, invece di lasciarlo in un cassetto.** Sui portatili compatibili puoi disattivare la sospensione alla chiusura del coperchio, così il server continua a funzionare anche da chiuso. Puoi anche spegnere lo schermo della console locale subito o dopo un breve intervallo.

## ❤️ Creato per la famiglia. Condiviso con tutti.

**JustVoxel è gratuito, open source e resterà gratuito.** Non ci sono abbonamenti, edizioni a pagamento o funzionalità da sbloccare pagando.

JustVoxel è nato come progetto personale che portavo avanti per hobby, per dare a mio figlio un server Minecraft dedicato. È diventato un’appliance completa per server Minecraft che ho deciso di condividere con tutti.

Lo sviluppo comprende test automatizzati, numerose prove pratiche e l’uso reale sul mio hardware. È un progetto personale che mantengo nel tempo libero.

L’obiettivo è semplice: permettere a famiglie, amici e comunità di ospitare il proprio server Minecraft senza complicazioni inutili o costi ricorrenti per il software.

## ✨ Ospitare Minecraft diventa più semplice

JustVoxel integra la gestione di Minecraft con il sistema operativo su cui funziona.

- 🎮 **Più server Minecraft** — esegui mondi e tipi di server diversi in modo indipendente sulla stessa appliance.
- 🖥️ **Centro di controllo web** — gestisci i server da computer, tablet o telefono.
- 🧩 **Plugin e mod** — trova e gestisci contenuti compatibili dai fornitori supportati.
- 💾 **Backup e ripristino** — proteggi ogni server con backup pianificati e manuali.
- 🌐 **Accesso remoto** — scegli tra quattro opzioni integrate per l’accesso privato e i tunnel di gioco.
- 🤖 **IA e automazione** — collega assistenti IA e applicazioni compatibili tramite MCP e REST.
- 💬 **Telegram e Discord** — comandi dei bot, notifiche e funzionalità per la community, tutti facoltativi.
- 🛡️ **Gestione del sistema** — gestisci rete, archiviazione, aggiornamenti, stato del sistema, log e comandi di alimentazione supportati senza dover imparare i relativi comandi Linux.

JustVoxel è pensato per famiglie, gruppi di amici, piccole community di Minecraft e per chi vuole avere un server proprio invece di noleggiare un tradizionale servizio di hosting Minecraft con pannello di controllo.

## 🖥️ Una sola appliance, due edizioni

### JustVoxel VM

L’edizione VM è pensata per macchine virtuali e ambienti in hosting come quelli elencati di seguito.

- Proxmox
- KVM / libvirt
- VMware
- Hyper-V
- VirtualBox
- VM in hosting o VPS che consentono di usare un’immagine personalizzata compatibile del sistema operativo

L’edizione VM include l’appliance Minecraft completa ed esclude i pacchetti per l’hardware fisico che non servono in una macchina virtuale.

### JustVoxel HWS

L’edizione HWS è pensata per l’installazione diretta su hardware fisico.

- un vecchio portatile
- un PC fisso riconvertito
- un mini PC
- un server domestico
- un server bare metal a noleggio che ammette supporti di installazione personalizzati

HWS aggiunge funzionalità per le macchine fisiche, tra cui l’integrazione con i gruppi di continuità (UPS) tramite NUT, gli strumenti SMART e NVMe, i sensori, i controlli del firmware e di UEFI, il firmware dei dispositivi, la diagnostica hardware e i controlli dello schermo e del coperchio dei portatili.

Entrambe le edizioni condividono il Centro di controllo di JustVoxel, la Management API, le procedure di gestione di Minecraft, il modello di archiviazione, i backup e la gestione della rete e degli aggiornamenti.

[Scopri le funzionalità delle edizioni VM e HWS](../docs/VARIANTS.md)

## ⚙️ Requisiti di sistema

JustVoxel è progettato per funzionare su un’ampia gamma di sistemi, dai PC, portatili e mini PC riutilizzati fino ai server dedicati e alle macchine virtuali.

Le risorse necessarie dipendono dall’edizione di Minecraft, dalle dimensioni del mondo, dal numero di giocatori attivi, dai plugin, dalle mod, dalla distanza di visualizzazione e dal numero di server Minecraft in esecuzione contemporaneamente.

Lo spazio di archiviazione necessario dipende dalle dimensioni dei mondi, dalle mod e dai plugin installati, dal numero di istanze Minecraft, dal periodo di conservazione dei backup e dagli aggiornamenti del sistema operativo. È possibile configurare spazio di archiviazione aggiuntivo separato per i dati di Minecraft e i backup.

| Componente | Configurazione iniziale consigliata |
| --- | --- |
| Architettura | x86-64 |
| Modalità di avvio | UEFI |
| CPU | 4 thread CPU o vCPU |
| RAM | 8 GiB per iniziare, 12–16 GiB consigliati per avere più margine |
| Spazio di archiviazione (VM/HWS) | 32 GiB o più, consigliata un’unità SSD/NVMe |
| Rete | Accesso a Internet per l’installazione e gli aggiornamenti |

Sono raccomandazioni generali, non requisiti minimi rigidi. Un piccolo mondo Minecraft con pochi giocatori può funzionare con 4 GiB di RAM, ma non è garantito che il gioco sia fluido. Mondi più grandi, server con molte mod, più giocatori e più istanze Minecraft in esecuzione contemporaneamente possono richiedere molte più risorse.

Consulta la [guida all’installazione](../docs/INSTALLER.md).

### 🖥️ Sul mio server

Uso JustVoxel anche sul mio server Minecraft dedicato, che gira su un Dell Micro PC compatto che ho riutilizzato.

Hardware:

- Dell Micro PC
- Intel Core i5-10400T, 6 core e 12 thread
- 32 GiB di RAM
- SSD NVMe da 256 GB

Non serve hardware aziendale costoso. Un computer riutilizzato può diventare un’ottima appliance dedicata a Minecraft, a condizione che abbia risorse sufficienti per l’uso previsto.

## 🚀 Installa JustVoxel

Una sola ISO di installazione supporta entrambe le edizioni di JustVoxel.

[⬇️ Scarica la ISO x86_64 di JustVoxel](https://sourceforge.net/projects/justvoxel/files/JustVoxel-x86_64.iso/download)

**Crea una chiavetta USB avviabile:** Scrivi l’immagine ISO su una chiavetta USB con [balenaEtcher](https://etcher.balena.io/), [Rufus](https://rufus.ie/en/), [Ventoy](https://www.ventoy.net/en/index.html), [Fedora Media Writer](https://fedoraproject.org/workstation/download/) o un altro strumento in grado di scrivere direttamente le immagini disco. Su Linux e altri sistemi simili a Unix funziona anche il metodo tradizionale con `dd`. La scrittura diretta di un’immagine sulla chiavetta USB ne cancella tutto il contenuto.

Scegli l’edizione adatta all’ambiente di installazione.

- **JustVoxel VM** per macchine virtuali e ambienti di hosting di VM compatibili
- **JustVoxel HWS** per PC, portatili, mini PC, server domestici fisici e hosting bare metal compatibile

Consulta la [guida all’installazione](../docs/INSTALLER.md) per installare il sistema, preparare i dischi ed effettuare il primo accesso.

## 🔒 Distribuzione sicura

**Amministrazione privata.** JustVoxel è progettato per essere amministrato tramite reti locali o private fidate. Il traffico HTTP locale non è cifrato. **Non esporre mai direttamente a Internet la porta HTTP predefinita dell’interfaccia web (TCP 8099).** Per l’amministrazione remota, usa una rete privata cifrata come Tailscale o NetBird e limita l’accesso agli utenti autorizzati e ai dispositivi fidati.

**Accesso pubblico a Minecraft.** Esponi solo le porte di gioco di Minecraft necessarie ai tuoi giocatori oppure usa un tunnel dedicato al gioco come Playit.gg. Mantieni privata l’amministrazione dell’appliance.

Lascia disattivate le integrazioni facoltative finché non ti servono e assegna a ogni utente o integrazione solo le autorizzazioni necessarie. Mantieni aggiornati JustVoxel e i tuoi componenti di Minecraft.

Per proteggere meglio i tuoi dati, configura JustVoxel in modo che salvi i backup su un dispositivo di archiviazione separato, ad esempio un’unità secondaria, un dispositivo USB o una risorsa di rete condivisa tramite SMB/NFS. Verifica periodicamente di poter ripristinare i backup.

Consulta la [politica di sicurezza](../SECURITY.md), la [guida all’interfaccia web](../docs/WEBUI.md) e la [guida alla rete](../docs/NETWORKING.md).

## 🏠 Pensato per Minecraft, aperto ad altri usi

JustVoxel è sviluppato e supportato principalmente come appliance per server Minecraft. Alla base c’è un normale **server AlmaLinux OS 10 bootc con Podman, Quadlet, systemd, SSH, NetworkManager e gli strumenti standard di amministrazione Linux**.

Gli utenti esperti possono usare la stessa macchina come server domestico per altri servizi ed eseguire altri container accanto a Minecraft.

Puoi installare manualmente servizi come questi.

- **Jellyfin** o **Plex** per i contenuti multimediali
- **Vaultwarden** per la gestione delle password
- **Immich** per la gestione di foto e video
- **Home Assistant Container** per la domotica
- **Nextcloud** per i file e la collaborazione
- **Syncthing** o **Navidrome**
- **OpenClaw** come agente o gateway IA self-hosted

Queste applicazioni **non sono gestite dal Centro di controllo di JustVoxel**. L’amministratore gestisce direttamente i relativi container Podman, le unità Quadlet, l’archiviazione, le porte, gli aggiornamenti, i backup, la configurazione del reverse proxy e i requisiti specifici di ciascuna applicazione.

JustVoxel gestisce l’appliance Minecraft. Per gli altri servizi, gli utenti esperti possono continuare a usare le normali procedure di Podman e Quadlet.

Anche durante la manutenzione, JustVoxel considera i container estranei a Minecraft di competenza dell’amministratore. Operazioni come **Ricomincia** in Minecraft non rimuovono i container Podman estranei a Minecraft.

La macchina può quindi continuare a funzionare principalmente come appliance Minecraft e, quando serve, fare anche da normale server domestico per applicazioni in container.

## 🎮 Crea il server Minecraft che vuoi

JustVoxel può eseguire contemporaneamente più server Minecraft indipendenti, purché la macchina disponga di memoria sufficiente e di porte libere.

Ogni server ha una propria identità, configurazione, ambiente di esecuzione, porte, dati, backup, comandi per il ciclo di vita e stato.

### Software server attualmente supportato

| Software server | Tipo di contenuti | Cross-play Java → Bedrock gestito |
| --- | --- | --- |
| **Paper** | Plugin | ✅ |
| **Purpur** | Plugin | ✅ |
| **Spigot** | Plugin | ✅ |
| **Pufferfish** | Plugin | ✅ |
| **Leaf** | Plugin | ✅ |
| **Fabric** | Mod | ✅ Se viene verificata la compatibilità esatta |
| **NeoForge** | Mod | ✅ Se viene verificata la compatibilità esatta |
| **Forge** | Mod | Solo Java |
| **Quilt** | Mod | Solo Java |
| **Vanilla Java** | Nessun plugin o mod | Solo Java |
| **Bedrock nativo** | Server Bedrock nativo | Client Bedrock nativi |

Scegli **Configurazione semplice** per creare il primo server con una procedura guidata, oppure **Configurazione avanzata** per avere più controllo su memoria, porte, archiviazione, backup, criteri di gestione delle versioni e opzioni di cross-play compatibili.

JustVoxel verifica la compatibilità di ogni funzionalità con il software server selezionato.

[Consulta i dettagli sul software server e sulla compatibilità](../docs/server-software.md)

## 🧩 Plugin e mod

Apri **Minecraft → Plugin e mod** per il server selezionato.

A seconda del tipo di server, JustVoxel può usare i seguenti cataloghi.

- [Modrinth](https://modrinth.com/)
- [Hangar](https://hangar.papermc.io/)
- [CurseForge](https://www.curseforge.com/minecraft) con la chiave API che hai configurato

Le installazioni supportate prevedono controlli di compatibilità, download verificati, backup a server spento, verifica del riavvio, registrazione della titolarità dei contenuti installati e misure di protezione per il recupero.

I server della famiglia Paper possono usare i cataloghi di plugin. Fabric, Forge, NeoForge e Quilt usano cataloghi di mod con controlli puntuali sul loader e sulla versione di Minecraft. Per scelta progettuale, Vanilla Java e Bedrock nativo non offrono un catalogo di plugin o mod.

[Scopri come gestire plugin e mod](../docs/plugin-workspace.md)

## 🌐 Rete Minecraft facoltativa

Puoi usare più server autonomi. **Non** serve un proxy.

Se vuoi un unico punto di accesso pubblico per più server compatibili, JustVoxel offre anche una **Rete Minecraft** facoltativa basata su Velocity.

Dal Centro di controllo puoi selezionare i server di backend supportati, configurare le porte pubbliche per Java e Bedrock, gestire la lobby virtuale e il messaggio di benvenuto e scegliere quali server fanno parte della rete.

Paper, Purpur, Pufferfish e Leaf sono supportati come backend della rete. Possono partecipare anche server Fabric/Quilt e Forge/NeoForge compatibili, se JustVoxel verifica la compatibilità richiesta con il proxy. Spigot, Vanilla e Bedrock nativo continuano a funzionare come server autonomi.

[Scopri la Rete Minecraft](../docs/minecraft-network.md)

## 🖥️ Il Centro di controllo

JustVoxel organizza il Centro di controllo intorno alle operazioni che puoi eseguire sui server, senza richiedere conoscenze dei meccanismi interni di Linux.

### Server Minecraft

Crea e gestisci più server, avviali o arrestali, controlla lo stato e i giocatori, modifica le impostazioni supportate e accedi agli strumenti specifici di ogni server.

### Plugin e mod

Trova contenuti compatibili, controlla i plugin e le mod installati, gestisci le aggiunte supportate e consulta le informazioni sul recupero quando una modifica richiede attenzione.

### Backup e archiviazione

Crea backup, consulta la cronologia, ripristina tutti i dati di un server, configura le destinazioni dei backup, importa ed esporta server e gestisci le risorse di archiviazione supportate.

### Rete

Gestisci Ethernet, Wi-Fi, **la risoluzione dei problemi di connessione** e l’accesso remoto. Le modifiche di rete che potrebbero interrompere la connessione prevedono il ripristino della configurazione precedente, così un’impostazione IP o Wi-Fi errata non ti lascia definitivamente senza accesso.

### Sistema

Controlla lo stato del sistema, le risorse, i log, gli aggiornamenti del sistema operativo, gli utenti e le impostazioni di sicurezza. Puoi anche eseguire le operazioni di alimentazione supportate e, solo su HWS, accedere ai controlli hardware.

### Connessioni IA e API

Collega applicazioni IA supportate, client MCP, automazioni via REST, Telegram e Discord senza dover predisporre un altro sistema di gestione.

Preferisci il terminale? JustVoxel include anche **mjust**, un’interfaccia interattiva di amministrazione da terminale che adotta lo stesso modello di sicurezza dell’appliance.

[Documentazione della WebUI](../docs/WEBUI.md) · [Guida a mjust](../docs/MJUST.md)

## 🌐 Scegli come far collegare i tuoi amici

JustVoxel integra attualmente quattro opzioni in **Rete → Accesso remoto**.

L’integrazione consente di consultare lo stato e offre procedure supportate per attivare, disattivare e, dove previsto, configurare il servizio.

| Opzione | Ideale per | Cosa offre |
| --- | --- | --- |
| **[Tailscale](https://tailscale.com/)** | Server privati per amici e familiari | Rete mesh privata tra dispositivi autorizzati |
| **[NetBird](https://netbird.io/)** | Reti private con accesso gestito | Rete privata con controllo degli account e delle regole di accesso |
| **[Playit.gg](https://playit.gg/)** | Accesso pubblico a Minecraft senza il consueto inoltro delle porte sul router | Tunnel di gioco pubblici e indirizzi di connessione |
| **[NordVPN Meshnet](https://meshnet.nordvpn.com/)** | Accesso privato tra dispositivi per gli utenti di NordVPN | Connettività Meshnet senza usare JustVoxel come client VPN commerciale |

### Quale opzione scegliere?

**🎮 I tuoi amici vogliono collegarsi senza installare un client VPN privato?**  
Parti da **Playit.gg**. I giocatori possono usare l’indirizzo pubblico del tunnel di gioco che hai configurato.

**🔒 Vuoi un server privato per dispositivi fidati?**  
Valuta **Tailscale** o **NetBird**.

**🌍 Usi già NordVPN Meshnet?**  
JustVoxel può gestire l’integrazione con Meshnet. Questa funzione è distinta dal collegamento dell’appliance a un normale server di uscita del servizio VPN commerciale di NordVPN.

Gli account, le regole configurate nel cloud e la configurazione dei tunnel restano di competenza del fornitore. JustVoxel gestisce l’integrazione supportata sul lato dell’appliance.

È possibile usare più servizi VPN o mesh contemporaneamente, ma le impostazioni di routing, DNS o firewall possono entrare in conflitto.

[Leggi la guida alla rete e all’accesso remoto](../docs/NETWORKING.md)

## 🤖 IA, MCP, REST e automazione

Vuoi chiedere lo stato del server a un assistente IA, collegare il tuo sistema di domotica o creare una procedura di controllo personalizzata?

JustVoxel offre **interfacce MCP e REST** integrate, disponibili in **Connessioni IA e API**.

Nella configurazione puoi scegliere tra applicazioni compatibili e tipi di connessione come questi.

- **OpenAI — ChatGPT e Codex**
- **Claude**
- **Grok**
- **Gemini**
- **GitHub Copilot**
- **Altra app IA / MCP**
- **Automazione / API REST**

Decidi tu a cosa può accedere ogni connessione.

I permessi vanno dal **Livello 1 — Sola lettura** alla gestione dei server e, solo con approvazione esplicita, al controllo avanzato del sistema. Puoi anche limitare le connessioni a determinati server Minecraft.

Per esporre l’interfaccia MCP o REST, JustVoxel non ha bisogno di una chiave API per un modello di IA. La compatibilità effettiva dipende dall’applicazione, dalle funzionalità dell’account o dell’abbonamento e dall’accesso alla rete.

Il gateway IA e API è disattivato per impostazione predefinita. Puoi attivarlo quando ti serve.

[Scopri le Connessioni IA e API](../docs/AI-API-CONNECTIONS.md)

## 💬 Telegram e Discord

JustVoxel include integrazioni native e facoltative con Telegram e Discord. Entrambe si appoggiano allo stesso backend di gestione della WebUI, che resta il riferimento per tutte le operazioni.

### Telegram

Un bot Telegram dedicato può offrire queste funzioni.

- stato dell’appliance e di Minecraft
- selezione del server e informazioni sui giocatori
- avvio, arresto e riavvio per gli utenti autorizzati alla gestione
- backup manuali
- verifica degli aggiornamenti di Minecraft e dei container
- informazioni sugli aggiornamenti del sistema operativo
- procedure di riavvio controllato
- notifiche facoltative sullo stato del server, sull’esito dei backup e sulla disponibilità di aggiornamenti

Telegram usa i propri permessi **Sola lettura** e **Gestione server** e non richiede un modello di IA.

[Configurazione e permessi di Telegram](../docs/TELEGRAM.md)

### Discord

Discord può offrire sia funzionalità Minecraft per la community sia strumenti di amministrazione.

I membri della community sul server Discord associato esplicitamente possono vedere le informazioni di base sullo stato del server e richiedere l’accesso a Minecraft, senza ricevere automaticamente i privilegi di amministrazione.

Gli amministratori di JustVoxel autorizzati su Discord possono eseguire le operazioni supportate sui server, tra cui avvio, arresto, riavvio, backup manuale, verifica degli aggiornamenti, gestione della Rete Minecraft e altre operazioni avanzate.

L’appartenenza al server Discord, l’accesso tramite la lista degli utenti autorizzati di Minecraft e l’amministrazione di JustVoxel restano permessi distinti.

[Configurazione di Discord, accesso per la community e amministrazione](../docs/DISCORD.md)

## 💾 Backup, ripristino, archiviazione e migrazione

I dati di Minecraft contano più dell’immagine dell’appliance.

JustVoxel conserva i dati di Minecraft e i backup al di fuori dell’installazione immutabile del sistema operativo e ti permette di scegliere separatamente dove salvarli.

Puoi scegliere tra queste opzioni di archiviazione.

- il file system di sistema
- dischi interni dedicati
- dispositivi di archiviazione USB
- partizioni o file system locali esistenti
- nuove partizioni create nello spazio non ancora allocato
- NFS
- SMB/CIFS

Ogni server può usare backup automatici e manuali. Il ripristino sostituisce tutti i dati persistenti del server selezionato e ne conserva l’identità in JustVoxel e la configurazione nell’appliance.

Per trasferire i server tra macchine o in caso di reinstallazione, JustVoxel offre anche procedure di **esportazione, importazione e recupero** sottoposte a revisione.

[Archiviazione](../docs/STORAGE.md) · [Ripristino](../docs/RESTORE.md) · [Migrazione](../docs/MIGRATION.md)

## 🛡️ Misure di sicurezza per le modifiche

La WebUI di JustVoxel gestisce le operazioni tramite l’appliance, senza eseguire comandi di shell arbitrari.

Le operazioni supportate adottano misure come queste.

- verifica della presenza di giocatori prima delle operazioni che possono interrompere il servizio
- revisione delle modifiche prima di selezionare Applica
- backup a server spento quando serve la possibilità di recuperare i dati dopo una modifica
- identificazione univoca dei server per evitare di confonderli
- verifica del riavvio e del funzionamento
- conservazione dello stato delle operazioni e del recupero
- possibilità di annullare le modifiche per le operazioni supportate
- checkpoint di NetworkManager per le modifiche di rete rischiose
- procedure distinte per gli aggiornamenti di Minecraft e del sistema operativo

La WebUI a cui accedi dal browser resta priva di privilegi. Le modifiche che richiedono privilegi passano attraverso l’agente di gestione locale di JustVoxel, tramite la sua API dedicata. Il browser non ha accesso a una shell di root.

## 🔄 Aggiornamenti di sistema separati da quelli di Minecraft

JustVoxel è un’appliance gestita tramite immagini, basata su Home Server Base 10 / AlmaLinux OS 10.

Gli aggiornamenti del sistema operativo sono gestiti separatamente dalle versioni di Minecraft e dagli aggiornamenti del software server, dei plugin, delle mod e dei container.

Aggiornare l’appliance non cambia la versione di Minecraft senza avvisarti. Modificare un server Minecraft non richiede di ricreare l’immagine del sistema operativo host.

[Documentazione sulla gestione del sistema](../docs/SYSTEM.md)

## 📊 Come si confronta JustVoxel con gli altri progetti?

JustVoxel integra il sistema operativo e la gestione di Minecraft in un’unica appliance gestita tramite immagini di sistema. MineOS Node offre anche un’appliance TurnKey convenzionale basata su Debian. La tabella include sia appliance sia applicazioni da installare.

| Funzionalità | JustVoxel | MineOS SvelteKit | Crafty Controller | MineOS Node |
| --- | :---: | :---: | :---: | :---: |
| Modello di distribuzione | ⭐ Sistema operativo immutabile per appliance | Docker / Compose | Docker, Linux, Windows, macOS | Node.js, Docker, TurnKey Linux |
| Più server Minecraft | ✅ | ✅ | ✅ | ✅ |
| Java e Bedrock | ✅ | ✅ | ✅ | 🟡 Java + supporto per versioni precedenti di PocketMine |
| Ricerca guidata di plugin e mod | ✅ Modrinth, Hangar, CurseForge | ✅ Modrinth, CurseForge | — | — |
| Gestione integrata dei proxy Minecraft | ✅ Velocity | ✅ Velocity, BungeeCord | — | 🟡 Supporto per BungeeCord |
| Backup e ripristino | ✅ | ✅ | ✅ | ✅ |
| Pianificazione generale delle attività | 🟡 Backup pianificati | ✅ | ✅ | ✅ |
| Amministrazione della rete e dello spazio di archiviazione dell’host | ⭐ | — | — | — |
| Accesso privato e tunnel di gioco integrati | ⭐ 4 fornitori | — | — | — |
| Gestione dell’inoltro delle porte sul router | ⭐ MikroTik RouterOS | — | — | — |
| Gestione e protezione tramite UPS | ⭐ NUT | — | — | — |
| Bot di messaggistica interattivi nativi | ⭐ Telegram, Discord | 🟡 Notifiche Discord tramite webhook | 🟡 Notifiche tramite webhook | — |
| Gateway per IA e automazione (MCP + REST) | ⭐ | — | — | — |
| Controlli del coperchio e dello schermo dei portatili | ✅ HWS | — | — | — |
| Aggiornamenti del sistema operativo immutabile dell’host | ⭐ bootc | — | — | — |
| Interfaccia di amministrazione da terminale | ✅ mjust | ✅ CLI/TUI | 🟡 Console del server Minecraft | ✅ CLI |

⭐ funzionalità distintiva &nbsp;•&nbsp; ✅ supportato &nbsp;•&nbsp; 🟡 funzionalità parziale o correlata &nbsp;•&nbsp; — non confermato dalla documentazione principale consultata

**Ultima revisione del confronto il 6 dicembre 2026.** Il confronto si basa sulla documentazione e sui repository ufficiali dei progetti. Non comprende prove comparative sul campo. Gli strumenti esterni possono offrire funzionalità aggiuntive.

MineOS SvelteKit, Crafty Controller e MineOS Node offrono la pianificazione generale delle attività. JustVoxel attualmente permette di pianificare i backup e prevede funzioni di pianificazione più ampie nella propria [roadmap](../docs/ROADMAP.md#scheduling).

Fonti ufficiali consultate

- [MineOS SvelteKit](https://github.com/freeman412/mineos-sveltekit) · [Versioni pubblicate](https://github.com/freeman412/mineos-sveltekit/releases)
- [Crafty Controller](https://craftycontrol.com/) · [Codice sorgente](https://gitlab.com/crafty-controller/crafty-4) · [Pianificatore delle attività](https://docs.craftycontrol.com/pages/user-guide/task-scheduler/) · [Gestione dei backup](https://docs.craftycontrol.com/pages/user-guide/backup-manager/) · [Webhook](https://docs.craftycontrol.com/pages/user-guide/webhooks/) · [Installazione su macOS](https://docs.craftycontrol.com/pages/getting-started/installation/macos/) · [Creazione di server Minecraft](https://docs.craftycontrol.com/pages/user-guide/server-creation/minecraft/)
- [MineOS Node](https://github.com/hexparrot/mineos-node) · [Documentazione](https://github.com/hexparrot/mineos-node/blob/master/docs/README.md)

Se una voce del confronto è inesatta, obsoleta o poco equa, apri una segnalazione. Sono benvenute anche le correzioni che rendono il confronto meno favorevole a JustVoxel.

## 📚 Documentazione

Le guide dettagliate dell’appliance si trovano nella [cartella della documentazione](../docs/).

Puoi partire da queste guide.

- [WebUI](../docs/WEBUI.md)
- [Ambiente di esecuzione di Minecraft](../docs/MINECRAFT_RUNTIME.md)
- [Software server](../docs/server-software.md)
- [Plugin e mod](../docs/plugin-workspace.md)
- [Rete Minecraft](../docs/minecraft-network.md)
- [Rete e accesso remoto](../docs/NETWORKING.md)
- [Connessioni IA e API](../docs/AI-API-CONNECTIONS.md)
- [Telegram](../docs/TELEGRAM.md)
- [Discord](../docs/DISCORD.md)
- [Archiviazione](../docs/STORAGE.md)
- [Ripristino](../docs/RESTORE.md)
- [Migrazione](../docs/MIGRATION.md)
- [Gestione del sistema](../docs/SYSTEM.md)
- [mjust](../docs/MJUST.md)

## 🛠️ Sviluppo e contributi

JustVoxel è un progetto open source e accoglie volentieri i contributi.

Che tu abbia esperienza nello sviluppo, sia appassionato di Linux, gestisca un server Minecraft o usi strumenti di sviluppo assistiti dall'IA, ci sono molti modi per aiutare a migliorare JustVoxel.

Sono apprezzati le segnalazioni di problemi, le proposte di nuove funzionalità, i miglioramenti alla documentazione, le traduzioni, le attività di test e i contributi al codice.

Sono benvenuti i contributi che fanno un uso responsabile dell'IA. Chi contribuisce deve rivedere le proprie modifiche, comprenderne l'impatto e documentare le verifiche appropriate.

Consulta la [guida per gli sviluppatori](../README-DEV.md) per l'architettura, il flusso di lavoro, le linee guida per contribuire e il processo di build.

## ⛏️ Software Minecraft ed EULA

JustVoxel **non** distribuisce i binari del server Minecraft, il software server di Mojang, un mondo già creato o un’EULA di Minecraft accettata in anticipo.

Durante la creazione del server, l’amministratore accetta l’EULA di Minecraft e JustVoxel prepara l’ambiente di esecuzione supportato per il server selezionato.

Minecraft, il software di Mojang, Paper, Purpur, Spigot, Pufferfish, Leaf, Fabric, NeoForge, Forge, Quilt, i plugin, le mod e gli altri componenti di terze parti restano soggetti alle rispettive licenze e condizioni di distribuzione.

## 📄 Licenza

JustVoxel è distribuito con licenza **Apache-2.0**. Consulta [LICENSE](../LICENSE).

Le note relative ai componenti di terze parti sono raccolte in [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md).
