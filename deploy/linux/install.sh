#!/usr/bin/env bash
# Install or update the OwO! Host services. Safe to run again; /etc/owohost/env and the password are kept.
#   sudo ./install.sh <owohost binary> <user that owns the VMs> <directory holding the VMs>...
set -Eeuo pipefail
[[ $EUID -eq 0 ]] || { echo "run with sudo" >&2; exit 1; }
[[ $# -ge 3 ]] || { echo "usage: $0 <owohost binary> <vm user> <vm directory>..." >&2; exit 1; }
binary=$1 user=$2
shift 2
here=$(cd "$(dirname "$0")" && pwd)
id "$user" >/dev/null
for dir in "$@"; do [[ -d $dir ]] || { echo "missing directory $dir" >&2; exit 1; }; done
# An installation from before the rename to OwO! Host is moved, not installed beside.
[[ ! -f /etc/systemd/system/owovm.service ]] || { echo "found an OwO! VM installation: run sudo owohostctl migrate first" >&2; exit 1; }

# Keep the running version for rollback. Copy, then rename: the old .previous may still be
# running (the root helper keeps the program it started with), and a running program cannot be
# overwritten in place.
if [[ -x /usr/local/bin/owohost ]]; then
  cp -p /usr/local/bin/owohost /usr/local/bin/owohost.previous.new
  mv -f /usr/local/bin/owohost.previous.new /usr/local/bin/owohost.previous
fi
install -m 755 "$binary" /usr/local/bin/owohost
# owohostctl ships beside the panel; putting it on the PATH lets `sudo owohostctl ...` work.
ctl=$(dirname "$binary")/owohostctl
if [[ -x $ctl && ! $ctl -ef /usr/local/bin/owohostctl ]]; then
  install -m 755 "$ctl" /usr/local/bin/owohostctl
fi
install -D -m 755 "$here/stop-guests.sh" /usr/local/lib/owohost/stop-guests.sh
for unit in owohost-vmrest owohost owohost-guests; do
  sed -e "s|@USER@|$user|g" -e "s|@VM_DIRS@|$*|g" "$here/$unit.service" >"/etc/systemd/system/$unit.service"
done
# Without a desktop session this file never exists, and vmrest cannot register VMs without it.
inventory=$(getent passwd "$user" | cut -d: -f6)/.vmware/inventory.vmls
if [[ ! -f $inventory ]]; then
  install -d -o "$user" -m 755 "$(dirname "$inventory")"
  printf '.encoding = "UTF-8"\n' >"$inventory"
  chown "$user" "$inventory"
fi
install -d -m 700 /etc/owohost
install -d -m 700 -o "$user" /var/lib/owohost
# Lets the panel's "download and update" finish without a password: this root-owned unit
# installs a download that passed the signature check. Turn it off with: owohostctl autoapply off
install -m 644 "$here/owohost-update.path" /etc/systemd/system/owohost-update.path
install -m 644 "$here/owohost-update.service" /etc/systemd/system/owohost-update.service
if [[ ! -f /etc/owohost/env ]]; then
  (
    umask 077
    cat >/etc/owohost/env <<ENV
# vmrest account created with: vmrest -C (run as $user)
OWOHOST_VMREST_USER=
OWOHOST_VMREST_PASSWORD=
OWOHOST_ENDPOINT=unix:///tmp/vmware-$user/vmrest.sock
# The address browsers use. auto: this host's LAN address once a password is set, else loopback only
OWOHOST_LISTEN=auto
# Example: -protect "Production VM" -host vmhost.lan
OWOHOST_ARGS=
ENV
  )
fi
systemctl daemon-reload
systemctl enable owohost-vmrest owohost-guests owohost
systemctl enable --now owohost-update.path
# Starting this only arms the shutdown hook; it touches no virtual machine.
systemctl start owohost-guests
# The root helper keeps running the program it started with: move it to the new one if it runs.
if systemctl is-active --quiet owohost-admin; then
  systemctl restart owohost-admin
fi

if [[ ! -x /usr/bin/vmrest ]]; then
  cat <<NOVMWARE
VMware Workstation is not installed: the panel runs without its VM pages. To add them, download
Workstation from Broadcom's support portal (you accept its licence there), install it, then run
  sudo systemctl start owohost-vmrest && sudo systemctl restart owohost
NOVMWARE
fi
# The vmrest account can be set up on the settings page, so only the panel password is required.
if [[ -f /var/lib/owohost/password ]]; then
  systemctl restart owohost-vmrest owohost
  systemctl --no-pager --lines=0 status owohost-vmrest owohost
else
  cat <<NEXT
Installed, not started yet. Next:
  1. sudo -u $user /usr/local/bin/owohost passwd -data /var/lib/owohost
  2. sudo systemctl start owohost-vmrest owohost
  3. Sign in to the panel and set up the vmrest account on the settings page
     (the address is in: sudo owohostctl url).
  4. Register each VM once (the panel lists only registered VMs): POST /api/vms/registration
     with {"name": "...", "path": "...vmx"} to the vmrest socket, as $user.
NEXT
fi
