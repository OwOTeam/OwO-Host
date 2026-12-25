#!/bin/sh
# Stop every running virtual machine of the current user, all at once: a soft stop where VMware
# Tools answers, else a suspend, as vmrun would wait for Tools until the host gives up and cuts
# the machine off.
vmrun=${VMRUN:-/usr/bin/vmrun}
# Without VMware Workstation there is nothing to stop.
[ -x "$vmrun" ] || exit 0
running=$("$vmrun" -T ws list) || exit 1
stop_machine() {
  # vmrun may print library warnings before its answer.
  case $("$vmrun" -T ws checkToolsState "$1" | tail -n 1) in
  running) "$vmrun" -T ws stop "$1" soft ;;
  *) "$vmrun" -T ws suspend "$1" hard ;;
  esac || echo "could not stop $1" >&2
}
printf '%s\n' "$running" | {
  while IFS= read -r vmx; do
    case $vmx in
    /*)
      echo "stopping $vmx"
      stop_machine "$vmx" &
      ;;
    esac
  done
  wait
}
