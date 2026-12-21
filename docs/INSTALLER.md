# Install JustVoxel

One x86_64 online installer supports **JustVoxel VM** for virtual machines and **JustVoxel HWS** for physical servers. The installer needs Internet access to download the selected stable edition from GitHub Container Registry (GHCR). The installed system also needs Internet access to download updates.

## Get the ISO

[⬇️ Download JustVoxel x86_64 ISO](https://sourceforge.net/projects/justvoxel/files/JustVoxel-x86_64.iso/download)

### Create a bootable USB

For installation on physical hardware, write the ISO to a USB drive. Common options include:

- [balenaEtcher](https://etcher.balena.io/) — graphical image writer for multiple desktop platforms.
- [Rufus](https://rufus.ie/en/) — a common option on Windows.
- [Ventoy](https://www.ventoy.net/en/index.html) — useful when you want to boot several ISO images from one USB drive.
- [Fedora Media Writer](https://fedoraproject.org/workstation/download/) — graphical image writer for Linux, Windows, and macOS.

JustVoxel uses a bootable ISO that supports direct writing. On Linux and other Unix-like systems, tools such as `dd` can write the ISO directly to the USB device.

**Writing an image directly to a USB drive erases everything on it.** Double-check that you selected the intended USB drive before writing. Selecting the wrong device can erase another disk.

Boot the physical machine from the prepared USB drive in UEFI mode.

## Prepare the machine

As a starting point, plan for four CPU threads or vCPUs and 8 GiB of RAM. We recommend 12–16 GiB for additional headroom. These are general recommendations. A small world with a few players may run with 4 GiB of RAM, though smooth gameplay cannot be guaranteed. Consider the Minecraft edition, world size, active player count, plugins, mods, view distance, and how many servers will run at the same time.

For both VM and HWS, we recommend at least 32 GiB of storage, preferably on an SSD or NVMe drive.

- **VM** — Create an x86_64 virtual machine with UEFI firmware, allocate the desired storage, and attach the JustVoxel ISO as boot media.
- **HWS** — Boot your physical server from the prepared JustVoxel USB drive in UEFI mode.

The graphical installer allows you to select the installation disk and choose between automatic and manual partitioning. Additional disks can remain connected during installation.

## Run the installer

1. On **Network**, connect to Ethernet or Wi-Fi. The installer checks access to GHCR. If the check fails, correct the connection and select **Check again**.
2. Set the date and time, then confirm the recommended edition or select the other one. The wizard checks that your selected image is available.
3. On **Installation method**, check the target disk. **Use entire disk erases the selected disk**, including its partitions and files. Choose **Manual partitioning** if you need to supply your own layout.
4. Read the login information, review the edition and storage choices, and start installation. When installation completes, remove the USB or detach the ISO and boot from the installed disk.

## First boot

Log in at the console as `voxel` with the initial password `voxel`. Change it at the first login prompt. Use the appliance WebUI or run `mjust` to start setup. Minecraft server creation and EULA acceptance happen in the appliance after installation.

Keep administration on a trusted local network or an encrypted private network with restricted access. Never expose the default HTTP WebUI port (TCP 8099) directly to the public Internet. For public play, expose only the required Minecraft game ports or use a dedicated game tunnel. See the [security policy](../SECURITY.md) and [networking guide](NETWORKING.md).

Reconnect additional storage after verifying the system boots. JustVoxel supports separate local storage and NFS/SMB targets for supported data and backup workflows. See the [storage guide](STORAGE.md), [SSH access guide](SSH.md), and [installer design](INSTALLER-DESIGN.md).
