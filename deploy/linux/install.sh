#!/usr/bin/env bash
# Install or update the OwO! VM services. Safe to run again; /etc/owovm/env and the password are kept.
#   sudo ./install.sh <owovm binary> <user that owns the VMs> <directory holding the VMs>...
set -Eeuo pipefail
[[ $EUID -eq 0 ]] || { echo "run with sudo" >&2; exit 1; }
[[ $# -ge 3 ]] || { echo "usage: $0 <owovm binary> <vm user> <vm directory>..." >&2; exit 1; }
binary=$1 user=$2
shift 2
here=$(cd "$(dirname "$0")" && pwd)
id "$user" >/dev/null
for dir in "$@"; do [[ -d $dir ]] || { echo "missing directory $dir" >&2; exit 1; }; done

# Keep the running version for rollback.
[[ ! -x /usr/local/bin/owovm ]] || cp -p /usr/local/bin/owovm /usr/local/bin/owovm.previous
install -m 755 "$binary" /usr/local/bin/owovm
# owovmctl ships beside the panel; putting it on the PATH lets `sudo owovmctl ...` work.
ctl=$(dirname "$binary")/owovmctl
if [[ -x $ctl && ! $ctl -ef /usr/local/bin/owovmctl ]]; then
  install -m 755 "$ctl" /usr/local/bin/owovmctl
fi
install -D -m 755 "$here/stop-guests.sh" /usr/local/lib/owovm/stop-guests.sh
for unit in owovm-vmrest owovm owovm-guests; do
  sed -e "s|@USER@|$user|g" -e "s|@VM_DIRS@|$*|g" "$here/$unit.service" >"/etc/systemd/system/$unit.service"
done
# Without a desktop session this file never exists, and vmrest cannot register VMs without it.
inventory=$(getent passwd "$user" | cut -d: -f6)/.vmware/inventory.vmls
if [[ ! -f $inventory ]]; then
  install -d -o "$user" -m 755 "$(dirname "$inventory")"
  printf '.encoding = "UTF-8"\n' >"$inventory"
  chown "$user" "$inventory"
fi
install -d -m 700 /etc/owovm
install -d -m 700 -o "$user" /var/lib/owovm
# Lets the panel's "download and update" finish without a password: this root-owned unit
# installs a download that passed the signature check. Turn it off with: owovmctl autoapply off
install -m 644 "$here/owovm-update.path" /etc/systemd/system/owovm-update.path
install -m 644 "$here/owovm-update.service" /etc/systemd/system/owovm-update.service
if [[ ! -f /etc/owovm/env ]]; then
  (
    umask 077
    cat >/etc/owovm/env <<ENV
# vmrest account created with: vmrest -C (run as $user)
OWOVM_VMREST_USER=
OWOVM_VMREST_PASSWORD=
OWOVM_ENDPOINT=unix:///tmp/vmware-$user/vmrest.sock
# The address browsers use. auto: this host's LAN address once a password is set, else loopback only
OWOVM_LISTEN=auto
# Example: -protect "Production VM" -host vmhost.lan
OWOVM_ARGS=
ENV
  )
fi
systemctl daemon-reload
systemctl enable owovm-vmrest owovm-guests owovm
systemctl enable --now owovm-update.path
# Starting this only arms the shutdown hook; it touches no virtual machine.
systemctl start owovm-guests

# The vmrest account can be set up on the settings page, so only the panel password is required.
if [[ -f /var/lib/owovm/password ]]; then
  systemctl restart owovm-vmrest owovm
  systemctl --no-pager --lines=0 status owovm-vmrest owovm
else
  cat <<NEXT
Installed, not started yet. Next:
  1. sudo -u $user /usr/local/bin/owovm passwd -data /var/lib/owovm
  2. sudo systemctl start owovm-vmrest owovm
  3. Sign in to the panel and set up the vmrest account on the settings page
     (the address is in: sudo owovmctl url).
  4. Register each VM once (the panel lists only registered VMs): POST /api/vms/registration
     with {"name": "...", "path": "...vmx"} to the vmrest socket, as $user.
NEXT
fi
