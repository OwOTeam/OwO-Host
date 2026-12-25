#!/usr/bin/env bash
# Install or update the OwO! Host services. Safe to run again: /etc/owohost/env stays, and so do
# autostart and passwordless updates when they were turned off.
#   sudo ./install.sh <owohost binary> <user the panel runs as> [directory holding the VMs]...
# owohostctl adds --no-restart: it restarts the services itself, after saving the settings.
set -Eeuo pipefail
[[ $EUID -eq 0 ]] || { echo "run with sudo" >&2; exit 1; }
restart=yes
if [[ ${1:-} == --no-restart ]]; then
  restart=no
  shift
fi
[[ $# -ge 2 ]] || { echo "usage: $0 <owohost binary> <user the panel runs as> [vm directory]..." >&2; exit 1; }
binary=$1 user=$2
shift 2
here=$(cd "$(dirname "$0")" && pwd)
units=/etc/systemd/system
id "$user" >/dev/null
# The directories as systemd reads them: quoted where needed, % doubled.
mounts=
known=$(sed -n 's/^RequiresMountsFor=//p' "$units/owohost-guests.service" 2>/dev/null || true)
for dir in "$@"; do
  word=${dir//%/%%}
  if [[ $word == *[[:space:]\"\'\\]* ]]; then
    word=${word//\\/\\\\}
    word="\"${word//\"/\\\"}\""
  fi
  if [[ ! -d $dir ]]; then
    # One kept from the last installation may be gone or not mounted now; a new one is a typo.
    [[ " $known " == *" $word "* ]] || { echo "missing directory $dir" >&2; exit 1; }
    echo "Note: the VM directory $dir is not there now. It stays in the settings; if the VMs moved, install again with their new directory."
  fi
  mounts+="${mounts:+ }$word"
done
# An installation from before the rename to OwO! Host is moved, not installed beside.
[[ ! -f $units/owovm.service ]] || { echo "found an OwO! VM installation: run sudo owohostctl migrate first" >&2; exit 1; }

# Installed before and turned off since: that choice stays.
turned_off() { [[ -f $units/$1 ]] && ! systemctl is-enabled --quiet "$1"; }
autostart=yes autoapply=yes
if turned_off owohost.service; then autostart=no; fi
if turned_off owohost-update.path; then autoapply=no; fi

# Copy, then rename: the old .previous may still be running (the root helper keeps the program it
# started with), and a running program cannot be overwritten in place.
keep_previous() {
  [[ -x $1 ]] || return 0
  cp -p "$1" "$1.previous.new"
  mv -f "$1.previous.new" "$1.previous"
}

# Given the installed program itself (sudo owohostctl install), there is nothing to copy, and the
# version kept for rollback must stay.
if [[ ! $binary -ef /usr/local/bin/owohost ]]; then
  keep_previous /usr/local/bin/owohost
  install -m 755 "$binary" /usr/local/bin/owohost
fi
# owohostctl ships beside the panel; putting it on the PATH lets `sudo owohostctl ...` work.
ctl=$(dirname "$binary")/owohostctl
if [[ -x $ctl && ! $ctl -ef /usr/local/bin/owohostctl ]]; then
  keep_previous /usr/local/bin/owohostctl # rollback switches both when their versions match
  install -m 755 "$ctl" /usr/local/bin/owohostctl
fi
install -D -m 755 "$here/stop-guests.sh" /usr/local/lib/owohost/stop-guests.sh
for unit in owohost-vmrest owohost owohost-guests; do
  text=$(<"$here/$unit.service")
  text=${text//@USER@/"$user"}
  if [[ -n $mounts ]]; then
    text=${text//@VM_DIRS@/"$mounts"}
  else
    text=${text/$'\n'RequiresMountsFor=@VM_DIRS@/}
  fi
  printf '%s\n' "$text" >"$units/$unit.service"
done
# Without a desktop session this file never exists, and vmrest cannot register VMs without it. The
# user makes it, not root, and without this terminal: what lies in their home is theirs to arrange.
# excl only ever writes a new file.
inventory=$(getent passwd "$user" | cut -d: -f6)/.vmware/inventory.vmls
if ! setsid -w runuser -u "$user" -- sh -c '
  umask 022; [ -e "$1" ] || [ -L "$1" ] || {
    mkdir -p -m 755 "$(dirname "$1")" && printf ".encoding = \"UTF-8\"\n" | dd of="$1" conv=excl status=none
  }' sh "$inventory" </dev/null; then
  echo "Note: $user could not create $inventory. Without it vmrest cannot register VMs; check who owns the folder, then install again."
fi
install -d -m 700 /etc/owohost
install -d -m 700 -o "$user" /var/lib/owohost
# Lets the panel's "download and update" finish without a password: this root-owned unit
# installs a download that passed the signature check. Turn it off with: owohostctl autoapply off
install -m 644 "$here/owohost-update.path" $units/owohost-update.path
install -m 644 "$here/owohost-update.service" $units/owohost-update.service
if [[ ! -f /etc/owohost/env ]]; then
  (
    umask 077
    cat >/etc/owohost/env <<ENV
# vmrest account created with: vmrest -C (run as $user)
OWOHOST_VMREST_USER=
OWOHOST_VMREST_PASSWORD=
OWOHOST_ENDPOINT=unix:///tmp/vmware-$user/vmrest.sock
# The address browsers use. auto: this host's LAN address, or the loopback without one
OWOHOST_LISTEN=auto
# Example: -protect "Production VM" -host vmhost.lan
OWOHOST_ARGS=
ENV
  )
fi
systemctl daemon-reload
systemctl enable owohost-guests
if [[ $autostart == yes ]]; then
  systemctl enable owohost-vmrest owohost
fi
if [[ $autoapply == yes ]]; then
  systemctl enable --now owohost-update.path
else
  echo "Passwordless updates stay off; turn them on with: sudo owohostctl autoapply on"
fi
# Starting this only arms the shutdown hook; it touches no virtual machine.
systemctl start owohost-guests
[[ $restart == yes ]] || exit 0

if [[ ! -x /usr/bin/vmrest ]]; then
  cat <<NOVMWARE
VMware Workstation is not installed: the panel runs without its VM pages. To add them, download
Workstation from Broadcom's support portal (you accept its licence there), install it, then run
this script again with the directory that holds the VMs.
NOVMWARE
fi
# A running service keeps the program it started with. The root helper moves first: a new panel may
# ask for something an old helper does not know.
if systemctl is-active --quiet owohost-admin; then
  systemctl restart owohost-admin
  echo "Restarted owohost-admin."
fi
if systemctl is-active --quiet owohost; then
  systemctl restart owohost-vmrest owohost
  echo "Restarted owohost-vmrest and owohost."
else
  cat <<NEXT
Installed, not started yet. Next:
  1. sudo owohostctl admin off      (starts the sign-in service, and nothing more)
  2. sudo systemctl start owohost-vmrest owohost
  3. sudo owohostctl url            (the address; sign in with an account of this host)
With VMware Workstation, set up the vmrest account on the panel's settings page.
NEXT
fi
