#!/bin/sh
# Soft-stop every running virtual machine of the current user, all at once.
vmrun=${VMRUN:-/usr/bin/vmrun}
# Without VMware Workstation there is nothing to stop.
[ -x "$vmrun" ] || exit 0
running=$("$vmrun" -T ws list) || exit 1
printf '%s\n' "$running" | {
  while IFS= read -r vmx; do
    case $vmx in
    /*)
      echo "stopping $vmx"
      "$vmrun" -T ws stop "$vmx" soft || echo "could not stop $vmx" >&2 &
      ;;
    esac
  done
  wait
}
