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

> **Nota sobre la traducción:** Esta traducción de JustVoxel se ha elaborado a partir del texto original en inglés con ayuda de la IA. Si encuentras alguna expresión inexacta, poco clara o poco natural, propón una corrección abriendo una [incidencia en GitHub](https://github.com/home-server-project/justvoxel/issues) o enviando una [solicitud de cambios (pull request)](https://github.com/home-server-project/justvoxel/pulls).

<p align="center">
  <strong>Tus servidores de Minecraft, en tu propio equipo, en un servidor dedicado de alquiler o en una máquina virtual alojada. Un único centro de control.</strong>
</p>

<p align="center">
  Un sistema para alojar tus propios servidores de Minecraft y gestionarlos desde el navegador sin tener que administrar el sistema operativo.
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
  <a href="#-instalar-justvoxel">Instalar</a> •
  <a href="#-alojar-servidores-de-minecraft-es-más-fácil">Funciones</a> •
  <a href="../docs/INSTALLER.md">Documentación</a>
</p>

<p align="center">
  <img src="../docs/images/justvoxel-showcase.webp" width="100%" alt="Vista general del centro de control de JustVoxel">
</p>

<details>
  <summary><strong>📸 Diseñado para facilitar la gestión. — Capturas reales de JustVoxel, desde la configuración hasta la gestión avanzada.</strong></summary>

  <table>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/control-center.webp"><img src="../docs/images/screenshots/control-center.webp" alt="Espacio de trabajo de JustVoxel estilo escritorio, con el Centro de control sobre un fondo de paisaje de vóxeles" width="100%"></a><br><sub><strong>Centro de control</strong></sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/minecraft-servers.webp"><img src="../docs/images/screenshots/minecraft-servers.webp" alt="Once instancias de Minecraft en funcionamiento con memoria, puertos de juego y controles de ejecución" width="100%"></a><br><sub><strong>Servidores de Minecraft</strong> — Servidores independientes en una misma instalación.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/plugins-mods.webp"><img src="../docs/images/screenshots/plugins-mods.webp" alt="Espacio de búsqueda de plugins y mods de JustVoxel con filtros por proveedor e información de compatibilidad" width="100%"></a><br><sub><strong>Plugins y mods</strong> — Explora los proveedores admitidos y sus versiones compatibles.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/simple-setup.webp"><img src="../docs/images/screenshots/simple-setup.webp" alt="Opciones de configuración simple y avanzada para crear un servidor de Minecraft" width="100%"></a><br><sub><strong>Configuración simple</strong> — Empieza con los valores recomendados.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/advanced-setup.webp"><img src="../docs/images/screenshots/advanced-setup.webp" alt="Asistente de configuración avanzada de Minecraft con opciones de software de servidor" width="100%"></a><br><sub><strong>Configuración avanzada</strong> — Elige el software, los recursos, el almacenamiento y más.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/server-migration.webp"><img src="../docs/images/screenshots/server-migration.webp" alt="Espacio de migración con las conversiones de software de servidor disponibles" width="100%"></a><br><sub><strong>Migración de servidores</strong> — Revisa los cambios de software y las clonaciones compatibles.</sub></td>
    </tr>
    <tr>
      <td align="center" width="50%"><a href="../docs/images/screenshots/storage-network.webp"><img src="../docs/images/screenshots/storage-network.webp" alt="Ventanas móviles de almacenamiento, actualizaciones del sistema operativo y configuración de red de Minecraft, con detalles de la instalación ocultos" width="100%"></a><br><sub><strong>Sistema y red de Minecraft</strong> — Gestiona el almacenamiento, las actualizaciones y los miembros de la red.</sub></td>
      <td align="center" width="50%"><a href="../docs/images/screenshots/remote-access.webp"><img src="../docs/images/screenshots/remote-access.webp" alt="Proveedores de acceso remoto, integraciones de mensajería y estado del sistema, con detalles de la instalación ocultos" width="100%"></a><br><sub><strong>Acceso remoto e integraciones</strong> — Red, bots y estado del sistema en un solo espacio.</sub></td>
    </tr>
  </table>

  <p align="center"><sub>Las capturas corresponden a una instalación de demostración. Se han ocultado algunos detalles propios de esa instalación.</sub></p>
</details>

JustVoxel es un sistema dedicado para alojar tus propios servidores de Minecraft. Instálalo en un PC, un portátil, un servidor físico o una máquina virtual compatibles, o en un servicio de alojamiento que te permita ejecutar tu propia imagen del sistema operativo. Después podrás gestionar Minecraft desde el navegador.

No tendrás que mantener una colección de scripts ni instalar un panel de gestión de Minecraft aparte.

¿Tienes un portátil o un PC antiguo? **Con JustVoxel HWS puedes aprovecharlo como servidor dedicado de Minecraft en vez de dejarlo en un cajón.** En los portátiles compatibles puedes desactivar la suspensión al cerrar la tapa para que el servidor siga funcionando. También puedes apagar la pantalla de la consola local al instante o tras un breve intervalo.

## ❤️ Creado para la familia. Compartido con todo el mundo.

**JustVoxel es gratuito, de código abierto y seguirá siendo gratuito.** No hay suscripciones, ediciones de pago ni funciones que haya que pagar para desbloquear.

JustVoxel empezó como un proyecto personal que hice por afición para que mi hijo tuviera un servidor dedicado de Minecraft. Acabó convirtiéndose en un sistema completo para alojar servidores de Minecraft que decidí compartir con todo el mundo.

El desarrollo incluye pruebas automatizadas, numerosas pruebas manuales y el uso diario en mi propio equipo. Mantengo este proyecto personal en mi tiempo libre.

El objetivo es sencillo: que las familias, los amigos y las comunidades puedan alojar su propio servidor de Minecraft sin complicaciones innecesarias ni gastos periódicos de software.

## ✨ Alojar servidores de Minecraft es más fácil

JustVoxel integra la gestión de Minecraft y la del sistema operativo en el que se ejecuta.

- 🎮 **Varios servidores de Minecraft** — ejecuta distintos mundos y tipos de servidor de forma independiente en un mismo equipo.
- 🖥️ **Centro de control web** — gestiona tus servidores desde un ordenador, una tableta o un móvil.
- 🧩 **Plugins y mods** — busca y gestiona contenido compatible de los proveedores admitidos.
- 💾 **Copias de seguridad y restauración** — protege cada servidor con copias programadas y manuales.
- 🌐 **Acceso remoto** — elige entre cuatro opciones integradas de acceso privado y túneles para juegos.
- 🤖 **IA y automatización** — conecta asistentes de IA y aplicaciones compatibles mediante MCP y REST.
- 💬 **Telegram y Discord** — usa bots para controlar el servidor, recibir notificaciones y gestionar la comunidad de forma opcional.
- 🛡️ **Gestión del sistema** — gestiona la red, el almacenamiento, las actualizaciones, el estado del sistema, los registros y las opciones de encendido y apagado disponibles sin tener que aprender comandos de Linux.

JustVoxel está pensado para familias, grupos de amigos, pequeñas comunidades de Minecraft y quienes prefieren tener su propio servidor en lugar de alquilar un panel de alojamiento de Minecraft tradicional.

## 🖥️ Un sistema, dos ediciones

### JustVoxel VM

Para máquinas virtuales y entornos de alojamiento como los siguientes.

- Proxmox
- KVM / libvirt
- VMware
- Hyper-V
- VirtualBox
- máquinas virtuales alojadas o servicios VPS que admitan una imagen personalizada compatible del sistema operativo

La edición VM incluye el sistema completo para alojar Minecraft y prescinde de los paquetes destinados al hardware físico que resultan innecesarios en una máquina virtual.

### JustVoxel HWS

Para instalar directamente en equipos físicos, como los siguientes.

- un portátil antiguo
- un ordenador de sobremesa reutilizado
- un mini PC
- un servidor doméstico
- un servidor físico dedicado de alquiler que permita usar medios de instalación personalizados

HWS añade funciones para equipos físicos, como la integración con sistemas de alimentación ininterrumpida (SAI) mediante NUT, herramientas SMART y NVMe, sensores, controles de firmware y UEFI, firmware de dispositivos, diagnóstico de hardware y controles de pantalla y tapa para portátiles.

Ambas ediciones comparten el centro de control de JustVoxel, la API de gestión, los procedimientos de Minecraft, el modelo de almacenamiento, las copias de seguridad, la gestión de la red y el proceso de actualización.

[Consulta las prestaciones de las ediciones VM y HWS](../docs/VARIANTS.md)

## ⚙️ Requisitos del sistema

JustVoxel está diseñado para funcionar en todo tipo de equipos, desde ordenadores de sobremesa, portátiles y mini PC reutilizados hasta servidores dedicados y máquinas virtuales.

Los recursos necesarios dependen de la edición de Minecraft, el tamaño del mundo, el número de jugadores activos, los plugins, los mods, la distancia de renderizado y cuántos servidores de Minecraft estén en marcha a la vez.

El espacio de almacenamiento necesario depende del tamaño de los mundos, de los mods y plugins instalados, del número de instancias de Minecraft, del tiempo que se guardan las copias de seguridad y de las actualizaciones del sistema operativo. Se puede configurar almacenamiento adicional por separado para los datos de Minecraft y las copias de seguridad.

| Componente | Configuración inicial recomendada |
| --- | --- |
| Arquitectura | x86-64 |
| Modo de arranque | UEFI |
| CPU | 4 hilos de CPU o vCPU |
| RAM | 8 GiB para empezar, con 12–16 GiB recomendados para tener más margen |
| Almacenamiento (VM/HWS) | 32 GiB o más, se recomienda una unidad SSD/NVMe |
| Red | Conexión a Internet para instalar y actualizar |

Son recomendaciones generales, no requisitos mínimos estrictos. Un mundo pequeño de Minecraft con unos pocos jugadores puede funcionar con 4 GiB de RAM, aunque no se puede garantizar que el juego vaya fluido. Los mundos más grandes, los servidores con muchos mods, un mayor número de jugadores y varias instancias de Minecraft en marcha a la vez pueden necesitar bastantes más recursos.

Consulta la [guía de instalación](../docs/INSTALLER.md).

### 🖥️ En mi propio servidor

También utilizo JustVoxel en mi propio servidor dedicado de Minecraft, que funciona en un Dell Micro PC compacto y reutilizado.

Hardware:

- Dell Micro PC
- Intel Core i5-10400T, 6 núcleos y 12 hilos
- 32 GiB de RAM
- SSD NVMe de 256 GB

No hace falta un equipo empresarial caro. Un ordenador reutilizado puede ser un excelente servidor dedicado de Minecraft si tiene recursos suficientes para el uso previsto.

## 🚀 Instalar JustVoxel

La misma ISO de instalación sirve para las dos ediciones de JustVoxel.

[⬇️ Descargar la ISO de JustVoxel para x86_64](https://sourceforge.net/projects/justvoxel/files/JustVoxel-x86_64.iso/download)

**Crea un USB de arranque:** Graba la imagen ISO en una memoria USB con [balenaEtcher](https://etcher.balena.io/), [Rufus](https://rufus.ie/en/), [Ventoy](https://www.ventoy.net/en/index.html), [Fedora Media Writer](https://fedoraproject.org/workstation/download/) u otra herramienta que permita escribir imágenes directamente en la unidad. En Linux y otros sistemas similares a Unix también puedes usar el método tradicional con `dd`. Al grabar la imagen directamente en la memoria USB, se borra todo su contenido.

Elige la edición que corresponda al equipo o al servicio donde vas a instalar JustVoxel.

- **JustVoxel VM** para máquinas virtuales y servicios compatibles de alojamiento de máquinas virtuales
- **JustVoxel HWS** para PC, portátiles, mini PC, servidores domésticos físicos y servicios compatibles de alquiler de servidores físicos dedicados

Consulta la [guía de instalación](../docs/INSTALLER.md) para saber cómo instalar el sistema, preparar el disco e iniciar sesión por primera vez.

## 🔒 Despliegue seguro

**Administración privada.** JustVoxel está diseñado para administrarse a través de redes locales o privadas de confianza. El tráfico HTTP local no está cifrado. **Nunca expongas directamente a Internet el puerto HTTP predeterminado de la interfaz web (TCP 8099).** Para la administración remota, utiliza una red privada cifrada como Tailscale o NetBird y restringe el acceso a usuarios autorizados y dispositivos de confianza.

**Acceso público a Minecraft.** Expón solo los puertos de juego de Minecraft que necesiten tus jugadores o utiliza un túnel dedicado al juego como Playit.gg. Mantén privada la administración del sistema.

Deja desactivadas las integraciones opcionales que no necesites y concede a cada usuario o integración solo los permisos necesarios. Mantén actualizados JustVoxel y tus componentes de Minecraft.

Para proteger mejor tus datos, configura JustVoxel para guardar las copias de seguridad en un dispositivo de almacenamiento aparte, como una unidad secundaria, un dispositivo USB o un recurso compartido de red SMB/NFS. Comprueba periódicamente que puedes restaurar tus copias de seguridad.

Consulta la [política de seguridad](../SECURITY.md), la [guía de la interfaz web](../docs/WEBUI.md) y la [guía de red](../docs/NETWORKING.md).

## 🏠 Un servidor para Minecraft que también admite otros usos

JustVoxel se desarrolla y se mantiene principalmente como sistema para alojar servidores de Minecraft. El sistema subyacente es un **servidor AlmaLinux OS 10 con bootc, Podman, Quadlet, systemd, SSH, NetworkManager y las herramientas habituales de administración de Linux**.

Los usuarios avanzados pueden utilizar el mismo equipo como servidor doméstico de uso más amplio y ejecutar otros contenedores junto a Minecraft.

Puedes desplegar manualmente servicios como los siguientes.

- **Jellyfin** o **Plex** para contenido multimedia
- **Vaultwarden** para gestionar contraseñas
- **Immich** para gestionar fotos y vídeos
- **Home Assistant Container** para domótica
- **Nextcloud** para compartir archivos y colaborar
- **Syncthing** o **Navidrome**
- **OpenClaw** como agente o pasarela de IA en tu propio servidor

Estas aplicaciones quedan **fuera de la gestión del centro de control de JustVoxel**. La persona que administra el equipo se encarga de sus contenedores Podman, Quadlets, almacenamiento, puertos, actualizaciones, copias de seguridad, configuración del proxy inverso y requisitos específicos de cada aplicación.

JustVoxel gestiona el sistema de Minecraft y deja el resto en manos de los usuarios avanzados, que pueden seguir utilizando Podman y Quadlet como de costumbre.

Durante el mantenimiento, JustVoxel trata los demás contenedores como servicios a cargo de quien administra el equipo. Los contenedores Podman ajenos a Minecraft quedan intactos al ejecutar operaciones como **Empezar de nuevo** en Minecraft.

Así, un equipo con JustVoxel puede dedicarse principalmente a Minecraft y funcionar también como servidor doméstico con contenedores cuando lo necesites.

## 🎮 Crea el servidor de Minecraft que quieras

JustVoxel puede ejecutar varios servidores de Minecraft independientes a la vez si el equipo dispone de suficiente memoria y de los puertos necesarios.

Cada servidor tiene su propia identidad, configuración, entorno de ejecución, puertos, datos, copias de seguridad, controles del ciclo de vida y estado.

### Software de servidor disponible

| Software de servidor | Tipo de contenido | Juego cruzado gestionado de Java a Bedrock |
| --- | --- | --- |
| **Paper** | Plugins | ✅ |
| **Purpur** | Plugins | ✅ |
| **Spigot** | Plugins | ✅ |
| **Pufferfish** | Plugins | ✅ |
| **Leaf** | Plugins | ✅ |
| **Fabric** | Mods | ✅ Si se confirma la compatibilidad exacta |
| **NeoForge** | Mods | ✅ Si se confirma la compatibilidad exacta |
| **Forge** | Mods | Solo Java |
| **Quilt** | Mods | Solo Java |
| **Vanilla Java** | Sin plugins ni mods | Solo Java |
| **Bedrock nativo** | Servidor Bedrock nativo | Clientes Bedrock nativos |

Elige **Configuración sencilla** para crear tu primer servidor paso a paso, o **Configuración avanzada** si quieres ajustar la memoria, los puertos, el almacenamiento, las copias de seguridad, la política de versiones y el juego cruzado cuando sea compatible.

JustVoxel comprueba qué funciones admite el software de servidor que has seleccionado.

[Consulta el software de servidor y los detalles de compatibilidad](../docs/server-software.md)

## 🧩 Plugins y mods

Abre **Minecraft → Plugins y mods** en el servidor seleccionado.

Según el tipo de servidor, JustVoxel puede utilizar los siguientes proveedores.

- [Modrinth](https://modrinth.com/)
- [Hangar](https://hangar.papermc.io/)
- [CurseForge](https://www.curseforge.com/minecraft) con la clave de API que hayas configurado

Las instalaciones admitidas incluyen comprobaciones de compatibilidad, descargas verificadas, copias de seguridad con el servidor parado, verificación tras el reinicio, un registro de los archivos que gestiona JustVoxel y medidas de recuperación.

Los servidores de la familia de Paper pueden usar catálogos de plugins. Fabric, Forge, NeoForge y Quilt utilizan catálogos de mods y comprueban la compatibilidad exacta con el cargador de mods y la versión de Minecraft. Por diseño, Vanilla Java y Bedrock nativo carecen de catálogo de plugins y mods.

[Más información sobre plugins y mods](../docs/plugin-workspace.md)

## 🌐 Red de Minecraft opcional

Puedes tener varios servidores independientes. **No necesitan un proxy.**

Si quieres ofrecer un único punto de acceso público a varios servidores compatibles, JustVoxel incluye una **Red de Minecraft** opcional basada en Velocity.

Desde el centro de control puedes seleccionar los servidores de destino compatibles, configurar los puertos públicos de Java y Bedrock, gestionar la sala de espera virtual y el mensaje de bienvenida, y decidir qué servidores forman parte de la red.

Paper, Purpur, Pufferfish y Leaf pueden formar parte de la red como servidores de destino. Los servidores compatibles de Fabric/Quilt y Forge/NeoForge también pueden participar si JustVoxel confirma que cumplen los requisitos de compatibilidad con el proxy. Spigot, Vanilla y Bedrock nativo siguen funcionando de forma independiente.

[Más información sobre la Red de Minecraft](../docs/minecraft-network.md)

## 🖥️ Conoce el centro de control

JustVoxel se organiza en torno a las tareas de gestión del servidor para que puedas realizarlas sin conocer los detalles internos de Linux.

### Servidores de Minecraft

Crea y gestiona varios servidores, inícialos o detenlos, consulta su estado y los jugadores, ajusta las opciones disponibles y accede a las herramientas de cada servidor.

### Plugins y mods

Busca contenido compatible, revisa los plugins y mods instalados, gestiona las incorporaciones admitidas y consulta la información de recuperación cuando un cambio requiera atención.

### Copias de seguridad y almacenamiento

Crea copias de seguridad, consulta el historial, restaura todos los datos de un servidor, configura dónde guardar las copias, importa y exporta servidores, y gestiona el almacenamiento compatible.

### Red

Gestiona Ethernet, Wi-Fi y el acceso remoto, y usa las herramientas de **diagnóstico de la conexión**. Los cambios de red que podrían interrumpir la conexión se pueden revertir para que un ajuste incorrecto de IP o Wi-Fi no te deje sin acceso de forma permanente.

### Sistema

Consulta el estado del sistema, los recursos, los registros, las actualizaciones del sistema operativo, los usuarios, la seguridad, las acciones de encendido y apagado disponibles y los controles de hardware exclusivos de HWS.

### Conexiones de IA y API

Conecta aplicaciones de IA compatibles, clientes MCP, automatizaciones mediante REST, Telegram y Discord sin tener que montar otro sistema de gestión.

¿Prefieres usar la terminal? JustVoxel también incluye **mjust**, una interfaz interactiva de administración desde la terminal que aplica las mismas medidas de seguridad del sistema.

[Documentación de la interfaz web](../docs/WEBUI.md) · [Guía de mjust](../docs/MJUST.md)

## 🌐 Elige cómo se conectan tus amigos

JustVoxel integra actualmente cuatro opciones de acceso remoto en **Red → Acceso remoto**.

Además de incluir los paquetes en la imagen, JustVoxel te permite consultar su estado, activarlos, desactivarlos y configurar la integración con el proveedor cuando corresponda.

| Opción | Ideal para | Qué ofrece |
| --- | --- | --- |
| **[Tailscale](https://tailscale.com/)** | Servidores privados para amigos y familiares | Red privada en malla entre dispositivos autorizados |
| **[NetBird](https://netbird.io/)** | Redes privadas con acceso gestionado | Red privada con control de cuentas y políticas de acceso |
| **[Playit.gg](https://playit.gg/)** | Acceso público a Minecraft sin redirigir puertos en el router | Túneles públicos para juegos y direcciones de conexión |
| **[NordVPN Meshnet](https://meshnet.nordvpn.com/)** | Acceso privado entre dispositivos para usuarios de NordVPN | Conexión por Meshnet sin usar JustVoxel como cliente de una VPN comercial |

### ¿Cuál me conviene?

**🎮 ¿Quieres que tus amigos se conecten sin instalar un cliente de VPN privada?**\
Echa un vistazo a **Playit.gg**. Los jugadores pueden usar la dirección pública del túnel que hayas configurado para el juego.

**🔒 ¿Quieres un servidor privado para dispositivos de confianza?**\
Valora **Tailscale** o **NetBird**.

**🌍 ¿Ya utilizas NordVPN Meshnet?**\
JustVoxel puede gestionar su integración con Meshnet. Es una función independiente de la conexión del equipo a un servidor de salida comercial de NordVPN.

Las cuentas, las políticas en la nube y la configuración del túnel se gestionan con el proveedor. JustVoxel se encarga de la parte de la integración que admite el equipo.

Puedes utilizar varios servicios de VPN o redes en malla a la vez, aunque pueden surgir conflictos de enrutamiento, DNS o reglas del cortafuegos.

[Consulta la guía de red y acceso remoto](../docs/NETWORKING.md)

## 🤖 IA, MCP, REST y automatización

¿Quieres consultar el estado del servidor con un asistente de IA, integrarlo en tu sistema domótico o crear tu propia automatización para controlarlo?

JustVoxel incluye **interfaces MCP y REST** en **Conexiones de IA y API**.

En la configuración puedes elegir entre aplicaciones compatibles y tipos de conexión como los siguientes.

- **OpenAI — ChatGPT y Codex**
- **Claude**
- **Grok**
- **Gemini**
- **GitHub Copilot**
- **Otra aplicación de IA o MCP**
- **Automatización / API REST**

Tú decides a qué puede acceder cada conexión.

Los permisos van desde el **Nivel 1 — Solo lectura** hasta la gestión de servidores y, únicamente con aprobación explícita, el control avanzado del sistema. También puedes limitar cada conexión a los servidores de Minecraft que selecciones.

Para ofrecer su interfaz MCP o REST, JustVoxel no necesita una clave de API de un modelo de IA. La compatibilidad con cada cliente depende de la aplicación, de las prestaciones de la cuenta o suscripción y del acceso a la red.

La pasarela de IA y API está desactivada hasta que la habilites.

[Más información sobre las conexiones de IA y API](../docs/AI-API-CONNECTIONS.md)

## 💬 Telegram y Discord

JustVoxel incluye integraciones nativas y opcionales con Telegram y Discord, que utilizan el mismo servicio central de gestión que la interfaz web.

### Telegram

Un bot dedicado de Telegram ofrece las siguientes funciones.

- consulta del estado de JustVoxel y de Minecraft
- selección del servidor y consulta de información sobre los jugadores
- inicio, parada y reinicio para usuarios con permisos de gestión
- copias de seguridad manuales
- revisión de las actualizaciones de Minecraft y de los contenedores
- información sobre las actualizaciones del sistema operativo
- procedimientos de reinicio controlado del equipo
- notificaciones opcionales sobre el estado del servidor, el resultado de las copias de seguridad y la disponibilidad de actualizaciones

Telegram utiliza sus propios permisos de **Solo lectura** y **Administración de servidores** y funciona sin un modelo de IA.

[Configuración y permisos de Telegram](../docs/TELEGRAM.md)

### Discord

Discord ofrece funciones tanto para la comunidad de Minecraft como para quienes administran el servidor.

Los miembros del servidor de Discord que se haya vinculado de forma explícita pueden consultar el estado básico del servidor y solicitar acceso a Minecraft. El acceso a estas funciones de comunidad no concede permisos de administración.

Los administradores de JustVoxel autorizados en Discord pueden realizar las acciones admitidas, como iniciar, detener o reiniciar servidores, crear copias de seguridad manuales, revisar actualizaciones, gestionar la Red de Minecraft y ejecutar otras acciones avanzadas.

La pertenencia al servidor de Discord, el acceso mediante la lista de jugadores permitidos de Minecraft y la administración de JustVoxel se rigen por permisos independientes.

[Configuración de Discord, acceso de la comunidad y administración](../docs/DISCORD.md)

## 💾 Copias de seguridad, restauración, almacenamiento y migración

Los datos de Minecraft importan más que la imagen de JustVoxel.

JustVoxel mantiene los datos de Minecraft y las copias de seguridad fuera de la instalación inmutable del sistema operativo. Puedes elegir por separado dónde guardar unos y otras.

Entre las opciones de almacenamiento admitidas se incluyen las siguientes.

- el sistema de archivos del equipo
- discos internos dedicados
- almacenamiento USB
- particiones o sistemas de archivos locales ya existentes
- particiones nuevas creadas en espacio que ya está sin asignar
- NFS
- SMB/CIFS

Cada servidor admite copias de seguridad automáticas y manuales. La restauración sustituye todos los datos persistentes del servidor seleccionado y conserva su identidad y configuración en JustVoxel.

Para trasladar servidores entre equipos o después de reinstalar el sistema, JustVoxel también ofrece procedimientos de **Exportación, importación y recuperación** con pasos de revisión.

[Almacenamiento](../docs/STORAGE.md) · [Restauración](../docs/RESTORE.md) · [Migración](../docs/MIGRATION.md)

## 🛡️ Diseñado para aplicar cambios con más seguridad

La interfaz web de JustVoxel ofrece operaciones definidas y evita la ejecución de comandos arbitrarios del intérprete de órdenes.

Las operaciones admitidas aplican medidas de seguridad como las siguientes.

- comprobación de si hay jugadores conectados antes de realizar acciones que puedan interrumpir el servicio
- revisión de los cambios antes de pulsar **Aplicar**
- copias de seguridad con el servidor parado cuando un cambio requiere protección para poder recuperar los datos
- comprobación de la identidad exacta de cada servidor para evitar que se confunda con otro
- verificación del reinicio y del funcionamiento del servidor
- conservación del estado de las operaciones y de la recuperación
- opciones para revertir las operaciones que lo admiten
- puntos de control de NetworkManager para cambios de red que entrañan riesgo
- procedimientos de actualización independientes para Minecraft y el sistema operativo

La interfaz web que se abre en el navegador funciona sin privilegios. Los cambios que requieren privilegios pasan por el agente de gestión local de JustVoxel y por las operaciones que ofrece su API. El navegador carece de acceso a un intérprete de órdenes con privilegios de root.

## 🔄 El sistema y Minecraft se actualizan por separado

JustVoxel se gestiona mediante imágenes y está basado en Home Server Base 10 / AlmaLinux OS 10.

Las actualizaciones del sistema operativo se gestionan por separado de las versiones de Minecraft, el software de servidor, los plugins, los mods y las actualizaciones de los contenedores.

Así puedes actualizar el equipo sin que cambie tu versión de Minecraft de forma inadvertida y modificar un servidor de Minecraft sin tener que volver a generar el sistema operativo del equipo.

[Documentación sobre la gestión del sistema](../docs/SYSTEM.md)

## 📊 ¿Cómo se compara JustVoxel con otros proyectos?

JustVoxel integra el sistema operativo y la gestión de Minecraft en un único sistema dedicado que se administra mediante imágenes. MineOS Node también ofrece un sistema dedicado TurnKey convencional basado en Debian. La tabla recoge opciones para instalar tanto sistemas dedicados como aplicaciones.

| Función | JustVoxel | MineOS SvelteKit | Crafty Controller | MineOS Node |
| --- | :---: | :---: | :---: | :---: |
| Modelo de despliegue | ⭐ Sistema operativo inmutable para un equipo dedicado | Docker / Compose | Docker, Linux, Windows, macOS | Node.js, Docker, TurnKey Linux |
| Varios servidores de Minecraft | ✅ | ✅ | ✅ | ✅ |
| Java y Bedrock | ✅ | ✅ | ✅ | 🟡 Java + compatibilidad con versiones antiguas de PocketMine |
| Búsqueda guiada de plugins y mods | ✅ Modrinth, Hangar, CurseForge | ✅ Modrinth, CurseForge | — | — |
| Gestión integrada de proxies de Minecraft | ✅ Velocity | ✅ Velocity, BungeeCord | — | 🟡 Compatibilidad con BungeeCord |
| Copias de seguridad y restauración | ✅ | ✅ | ✅ | ✅ |
| Programación general de tareas | 🟡 Copias de seguridad programadas | ✅ | ✅ | ✅ |
| Administración de la red y el almacenamiento del equipo | ⭐ | — | — | — |
| Acceso privado y túneles para juegos integrados | ⭐ 4 proveedores | — | — | — |
| Gestión del redireccionamiento de puertos del router | ⭐ MikroTik RouterOS | — | — | — |
| Gestión y protección mediante SAI | ⭐ NUT | — | — | — |
| Bots de mensajería interactivos nativos | ⭐ Telegram, Discord | 🟡 Notificaciones de Discord mediante webhooks | 🟡 Notificaciones mediante webhooks | — |
| Pasarela para IA y automatización (MCP + REST) | ⭐ | — | — | — |
| Controles de tapa y pantalla para portátiles | ✅ HWS | — | — | — |
| Actualizaciones del sistema operativo inmutable del equipo | ⭐ bootc | — | — | — |
| Interfaz de gestión en terminal | ✅ mjust | ✅ CLI/TUI | 🟡 Consola del servidor de Minecraft | ✅ CLI |

⭐ función destacada &nbsp;•&nbsp; ✅ compatible &nbsp;•&nbsp; 🟡 función parcial o relacionada &nbsp;•&nbsp; — sin confirmar en la documentación principal revisada

**Última revisión de la comparación el 6 de diciembre de 2026.** La comparación se basa en la documentación y los repositorios oficiales de los proyectos. No incluye pruebas prácticas comparativas. Las herramientas externas pueden aportar funciones adicionales.

MineOS SvelteKit, Crafty Controller y MineOS Node ofrecen programación general de tareas. JustVoxel permite programar copias de seguridad y contempla más opciones de programación en su [hoja de ruta](../docs/ROADMAP.md#scheduling).

Fuentes oficiales revisadas

- [MineOS SvelteKit](https://github.com/freeman412/mineos-sveltekit) · [Versiones publicadas](https://github.com/freeman412/mineos-sveltekit/releases)
- [Crafty Controller](https://craftycontrol.com/) · [Código fuente](https://gitlab.com/crafty-controller/crafty-4) · [Programador de tareas](https://docs.craftycontrol.com/pages/user-guide/task-scheduler/) · [Gestor de copias de seguridad](https://docs.craftycontrol.com/pages/user-guide/backup-manager/) · [Webhooks](https://docs.craftycontrol.com/pages/user-guide/webhooks/) · [Instalación en macOS](https://docs.craftycontrol.com/pages/getting-started/installation/macos/) · [Creación de servidores de Minecraft](https://docs.craftycontrol.com/pages/user-guide/server-creation/minecraft/)
- [MineOS Node](https://github.com/hexparrot/mineos-node) · [Documentación](https://github.com/hexparrot/mineos-node/blob/master/docs/README.md)

Si algún dato de la comparación es incorrecto, está desactualizado o te parece injusto, abre una incidencia. También son bienvenidas las correcciones que dejen a JustVoxel en una posición menos favorable.

## 📚 Documentación

Las guías detalladas de JustVoxel están en el [directorio de documentación](../docs/).

Puedes empezar por estas guías.

- [Interfaz web](../docs/WEBUI.md)
- [Entorno de ejecución de Minecraft](../docs/MINECRAFT_RUNTIME.md)
- [Software de servidor](../docs/server-software.md)
- [Plugins y mods](../docs/plugin-workspace.md)
- [Red de Minecraft](../docs/minecraft-network.md)
- [Red y acceso remoto](../docs/NETWORKING.md)
- [Conexiones de IA y API](../docs/AI-API-CONNECTIONS.md)
- [Telegram](../docs/TELEGRAM.md)
- [Discord](../docs/DISCORD.md)
- [Almacenamiento](../docs/STORAGE.md)
- [Restauración](../docs/RESTORE.md)
- [Migración](../docs/MIGRATION.md)
- [Gestión del sistema](../docs/SYSTEM.md)
- [mjust](../docs/MJUST.md)

## 🛠️ Desarrollo y contribuciones

JustVoxel es un proyecto de código abierto y las contribuciones son bienvenidas.

Tanto si tienes experiencia en desarrollo como si te entusiasma Linux, administras un servidor de Minecraft o trabajas con herramientas de desarrollo asistido por IA, hay muchas formas de ayudar a mejorar JustVoxel.

Agradecemos los informes de errores, las propuestas de funcionalidades, las mejoras en la documentación, las traducciones, las pruebas y las aportaciones de código.

Las contribuciones que hacen un uso responsable de la IA son bienvenidas. Quienes contribuyan deben revisar sus cambios, comprender su impacto y aportar comprobaciones adecuadas.

Consulta la [guía de desarrollo](../README-DEV.md) para conocer la arquitectura, el flujo de trabajo de desarrollo, las pautas para contribuir y el proceso de compilación.

## ⛏️ Software de Minecraft y EULA

JustVoxel **no** incluye binarios de servidor de Minecraft, software de servidor de Mojang, un mundo creado de antemano ni un EULA de Minecraft aceptado previamente.

Al crear el servidor, la persona que lo administra acepta el EULA de Minecraft y JustVoxel prepara el entorno de ejecución del software de servidor compatible que se haya seleccionado.

Minecraft, el software de Mojang, Paper, Purpur, Spigot, Pufferfish, Leaf, Fabric, NeoForge, Forge, Quilt, los plugins, los mods y otros componentes de terceros conservan sus propias licencias y condiciones de distribución.

## 📄 Licencia

JustVoxel se distribuye bajo la licencia **Apache-2.0**. Consulta [LICENSE](../LICENSE).

Los avisos de terceros se recogen en [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md).
