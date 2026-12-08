# SiloOS

> Install the operating system that runs Silo and nothing else.

SiloOS is a bootable image that runs Silo and nothing else: the control plane, its database, Caddy for HTTPS and a small embedding model for memories and Knowledge, under one unprivileged user on rootless Podman. The system is read-only and updates as a whole image, with the previous one kept to roll back to.

It runs as a VM (QEMU/KVM, Proxmox, VMware, Hyper-V, Incus, the large clouds) or on bare metal, on AMD64 and ARM64. Each hypervisor's guest agent is built in.

## Get the media

Every [GitHub Release](https://github.com/d-513/silo-agent/releases) carries the media for both architectures, named `silo-os-<version>-<x86_64|aarch64>.<ext>`, with a `SHA256SUMS` file.

| File | For |
| --- | --- |
| `.iso` | Bare metal, or any VM you install by hand |
| `.qcow2` | QEMU, libvirt, Proxmox, Incus, OpenStack |
| `.raw.zst` | Writing straight onto a drive |
| `.vmdk` | VMware |
| `.vhd.zst` | Azure, Hyper-V |
| `-gce.tar.gz` | Google Cloud |

A file over 2 GiB is split into `.partNN` pieces. Join them with `cat` before use; the checksum is of the whole file.

The media are the same for everyone. No user, key or setting is baked in.

## Boot it

Give it at least **4 CPUs, 8 GB of memory and 60 GB of disk**; Bots are containers inside it, so more of each means more Bots at once. A disk image's root grows to fill whatever disk you give it at first boot.

The examples use the x86_64 files of `v1.0.0`; use the newest [release](https://github.com/d-513/silo-agent/releases), and `aarch64` on ARM.

**Bare metal**

**From the ISO.** Write it to a USB stick and boot the machine from it. The install is unattended and the machine restarts into SiloOS.

```sh
sudo dd if=silo-os-v1.0.0-x86_64.iso of=/dev/sdX bs=4M status=progress oflag=sync
```

**Danger.**

The ISO installs to the first disk it finds and **erases it**. On a machine with several disks, build an ISO that names the disk (`images/os/README.md` in the repository).

**Or write the disk directly**, from another system, onto the drive the machine will boot:

```sh
zstd -dc silo-os-v1.0.0-x86_64.raw.zst | sudo dd of=/dev/sdX bs=4M status=progress oflag=sync
```

**Proxmox**

Copy the `.qcow2` to the Proxmox host, then make the VM from it:

```sh
qm create 120 --name silo --cores 4 --memory 8192 --cpu host \
  --net0 virtio,bridge=vmbr0 --agent 1 --serial0 socket \
  --scsihw virtio-scsi-single \
  --scsi0 local-lvm:0,import-from=/root/silo-os-v1.0.0-x86_64.qcow2 \
  --boot order=scsi0
qm resize 120 scsi0 60G
qm start 120
```

The console is the VM's **Console** tab (or `qm terminal 120` for the serial port). For an SSH login of your own, add a **Cloud-Init** drive (Hardware → Add) and fill in its user and key before the first start.

**libvirt / QEMU**

```sh
cp silo-os-v1.0.0-x86_64.qcow2 /var/lib/libvirt/images/silo.qcow2
qemu-img resize /var/lib/libvirt/images/silo.qcow2 60G
virt-install --name silo --memory 8192 --vcpus 4 --cpu host-passthrough \
  --import --disk /var/lib/libvirt/images/silo.qcow2,bus=virtio \
  --osinfo detect=on,require=off --network default --graphics none
```

`--graphics none` puts the console in your terminal (Ctrl+] leaves). Add `--cloud-init user-data=user-data.yaml` for a login of your own.

**Incus**

```sh
incus image import silo-os-v1.0.0-x86_64-incus-metadata.tar.xz silo-os-v1.0.0-x86_64.qcow2 --alias silo-os
incus init silo-os silo --vm -c limits.cpu=4 -c limits.memory=8GiB -d root,size=60GiB
incus start silo
incus console silo     # Ctrl+a q leaves
```

In the Incus web UI, upload `silo-os-v1.0.0-x86_64-incus.tar.zst` as the image instead: it is the same image as one file (`incus image import silo-os-v1.0.0-x86_64-incus.tar.zst --alias silo-os` on the command line too). Make the instance a VM.

The Incus agent is built in, so `incus exec silo -- bash` gives a root shell without SSH. If the VM does not start under Secure Boot, add `-c security.secureboot=false` to `incus init`.

**VMware**

**Workstation or Fusion:** make a new VM (Linux, Fedora 64-bit), choose **Use an existing virtual disk** and pick the `.vmdk`, then grow the disk to 60 GB in the VM's settings.

**ESXi:** upload the `.vmdk` to a datastore and convert it there, then make a VM (Linux, Fedora 64-bit) with it as an existing hard disk:

```sh
vmkfstools -i silo-os-v1.0.0-x86_64.vmdk silo.vmdk -d thin
vmkfstools -X 60G silo.vmdk
```

**Hyper-V**

Unpack the disk, turn it into a VHDX of the right size, and make a VM with it:

```powershell
zstd -d silo-os-v1.0.0-x86_64.vhd.zst
Convert-VHD silo-os-v1.0.0-x86_64.vhd silo.vhdx
Resize-VHD silo.vhdx -SizeBytes 60GB
New-VM -Name silo -Generation 2 -MemoryStartupBytes 8GB -VHDPath .\silo.vhdx -SwitchName "Default Switch"
Set-VMProcessor silo -Count 4
Set-VMFirmware silo -SecureBootTemplate MicrosoftUEFICertificateAuthority
Start-VM silo
```

The console is **Connect** in Hyper-V Manager.

**Cloud**

Each cloud takes its own file. Upload it, register it as an image, then start an instance from it with at least 4 vCPUs and 8 GB. Paste your cloud-init into the instance's **user data** for an SSH login.

| Cloud | File | Register it as |
| --- | --- | --- |
| Google Cloud | `-gce.tar.gz` | `gcloud compute images create silo-os --source-uri gs://<bucket>/<file> --guest-os-features UEFI_COMPATIBLE` |
| Azure | `.vhd.zst`, unpacked | A managed disk from the `.vhd`, then an image (Generation 1) |
| AWS | `.raw.zst`, unpacked | `aws ec2 import-snapshot`, then `register-image` from the snapshot |
| Hetzner, OpenStack, others | `.qcow2` | The platform's custom image upload |

A cloud's firewall decides what reaches the machine: open what [Network](../../pages/setup/network.md) lists.

## First sign-in

1. **Read the console.** The machine's screen and first serial port show where Silo is and the first admin:

   ```
   SiloOS  ·  https://192.168.1.20
   First sign-in: admin@silo.local / k7mp-x3qa-9ten  (change the password once in)
   ```

   The first start pulls Silo's images, which takes a few minutes.

2. **Sign in.** Open `https://<address>`. The browser warns once, because the certificate is Silo's own until there is a domain. The first admin's first sign-in opens Admin. Change the password on the Account page.

3. **Give it a name.** Point a name at the machine and set **Admin → Settings → Server → Public URL** to `https://<that name>`. A public domain gets a Let's Encrypt certificate within about 15 seconds; on a LAN, see [Network](../../pages/setup/network.md#names-and-certificates).

Then go on with [Getting started](../../pages/setup/getting-started.md).

A machine installed this way has no user account and no password. The web console is the only way in, and it needs no other.

## With a login of your own

SiloOS carries cloud-init. Where something hands it user-data (a cloud's "user data" box, Proxmox's cloud-init tab, Incus, a NoCloud seed), it can set up an SSH login, the host name and Silo's first settings. With nothing to read it turns itself off.

```yaml
#cloud-config
users:
  - default            # the user "admin", with the key your cloud holds
ssh_authorized_keys:
  - ssh-ed25519 AAAA… you@laptop
hostname: silo
```

The repository's `images/os/cloud-init/user-data.example.yaml` is the full example, including a first admin of your own. When user-data names one, none is generated and none is shown on the console.

## A machine already running bootc

A Fedora, CentOS Stream or RHEL bootc machine switches over in place:

```sh
sudo bootc switch ghcr.io/d-513/silo-os:latest && sudo reboot
```

## Updates

A machine follows a **channel**, which is a tag of the `silo-os` image:

| Channel | What it gets |
| --- | --- |
| `latest` | Stable releases |
| `master` | A build of every push to `master` |
| `vX.Y.Z` | That one version, until you move it |

The media of the newest release follow `latest`. **Admin → SiloOS → Updates** sets the channel and the policy: Off, Download, or Download and restart, at an hour you pick. The default downloads at 04:00 and waits for you to restart.

An update never moves to an older image. To go back, roll back to the previous one, which is kept.

The OS and Silo are one release: each SiloOS version runs the control plane, Bot, gateway and sidecar images of the same build. Updating the OS is how you update Silo.

## Run it from the console

**Admin → SiloOS** holds the host name, the network, updates, optional services, power and logs. A network change undoes itself unless you confirm it in time, so one that cuts you off does not strand the machine.

Memories and Knowledge search work from the first boot: the machine runs [the Silo Embedder](../../pages/config/models.md#the-silo-embedder) on its CPU and names it as the default embedding model. Every other model is yours to choose under **Admin → Settings → Models**, this one included. If you embed elsewhere, switch the embedder off under **Admin → SiloOS → Optional services**: it stops and stays off across restarts and updates.

HTTPS is under **Admin → Settings → HTTPS**: the issuer, a DNS provider for wildcard certificates, and the root certificate of Silo's own authority to install on your devices.

With a shell, `siloctl` works the services:

```sh
siloctl status           # silo, silodb, silocaddy, siloembed
siloctl logs silo        # the journal, followed
siloctl restart silo     # after editing /etc/silo/silo.env
sudo bootc status        # the image this machine runs, and the next one
sudo bootc rollback      # back to the previous image
```

## Not covered

- The images are not signed yet, so a machine trusts the registry.
- A proxy of yours above SiloOS: every visitor reaches Silo as the proxy's address ([Reverse proxy](../../pages/setup/reverse-proxy.md)).
- The console edits a wired connection's IPv4 only. Wi-Fi, IPv6, bonds and VLANs are shown, not edited.
- SSH keys, a firewall and backups are not managed from the console.
- The first start needs the network: Silo's images are pulled then, not carried in the OS.
