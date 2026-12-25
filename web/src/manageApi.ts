import { useEffect, useState } from "react";
import { failure } from "./failure";
import { fmt, t } from "./i18n";

export interface Capabilities {
  canCreate: boolean;
  vmDir: string;
  imagesDir: string;
  guests: string[];
  guestTable: Guest[];
  maxCpu: number;
  minMemoryMiB: number;
  maxMemoryMiB: number;
  maxDiskGiB: number;
  maxImageBytes: number;
}
export interface Guest {
  id: string;
  name: string;
  family: "windows" | "linux" | "bsd" | "other";
  firmware: "bios" | "efi";
  tpm?: boolean;
}
export interface ImageInfo {
  name: string;
  sizeBytes: number;
  modified: string;
  usedBy: string[];
  label: string;
  /** The guestOS the installer seems to be for, "" when unknown; family alone when only that is known. */
  guest: string;
  family: string;
}

/** Calls the API and returns the error code the server sent, or "apiError" when it cannot be reached. */
export async function call<T = Record<string, never>>(
  method: string,
  url: string,
  body?: unknown,
): Promise<{ ok: boolean; data: T; error: string }> {
  try {
    const response = await fetch(url, {
      method,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await response.json().catch(() => ({}));
    return { ok: response.ok, data, error: response.ok ? "" : (data.error ?? "failed") };
  } catch {
    return { ok: false, data: {} as T, error: "apiError" };
  }
}

export const manageMessages: Record<string, string> = {
  invalidSpec: t.mgInvalidSpec,
  vmrestForbidden: t.opVmrestForbidden,
  invalidName: t.mgInvalidName,
  confirmRequired: t.mgConfirmRequired,
  imageMissing: t.mgImageMissing,
  limitsNotAccepted: t.w11MustAccept,
  notWindows11: t.w11NotMedia,
  protected: t.mgProtected,
  notFound: t.mgNotFound,
  exists: t.mgExists,
  busy: t.powerBusy,
  stateConflict: t.mgStateConflict,
  inUse: t.mgInUse,
  hasSnapshots: t.mgHasSnapshots,
  hasClones: t.mgHasClones,
  snapshotPath: t.mgSnapshotPath,
  vmxEncoding: t.mgVmxEncoding,
  interrupted: t.mgInterrupted,
  noSlot: t.mgNoSlot,
  noConsolePort: t.mgNoConsolePort,
  tooLarge: t.mgTooLarge,
  stalled: t.mgStalled,
  tooManyUploads: t.mgTooManyUploads,
  noSpace: t.mgNoSpace,
  unsupported: t.mgUnsupported,
  saveFailed: t.mgSaveFailed,
  unavailable: t.mgUnavailable,
  noVMDir: t.mgNoVMDir,
  noSuchDisk: t.placeNone,
  readOnlyDisk: t.placeNotWritable,
  outsideVMDir: t.mgOutsideVMDir,
  notOwned: t.mgNotOwned,
};
export const manageError = (code: string) => failure(code, manageMessages);

/** Why deleting a VM or a snapshot was refused, with the linked clones that still need it. */
export const deleteError = (result: { error: string; data: { clones?: string[] } }) =>
  result.error === "hasClones" && result.data.clones?.length ? fmt(t.mgHasClonesNamed, { names: result.data.clones.join(", ") }) : manageError(result.error);

/** The latest work on a VM's disks. It runs on the host and goes on when the page is closed. */
export interface DiskTask {
  action: "defragment" | "shrink" | "growDisk";
  running: boolean;
  error: string;
}
export const diskTask = (id: string) => call<{ task: DiskTask | null }>("GET", "/api/v1/vms/" + encodeURIComponent(id) + "/maintenance");

/** Waits until the work on a VM's disks has ended and returns its error code, "" when it went well. */
export async function diskTaskEnd(id: string): Promise<string> {
  for (;;) {
    const result = await diskTask(id);
    if (result.error === "loginRequired") return result.error;
    if (result.ok && !result.data.task) return "interrupted";
    if (result.ok && !result.data.task!.running) return result.data.task!.error;
    await new Promise((wake) => setTimeout(wake, 3000));
  }
}

/** Capabilities of this panel. null means managing is not available here; undefined means still loading. */
export function useManage(enabled = true) {
  const [caps, setCaps] = useState<Capabilities | null | undefined>(undefined);
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    void (async () => {
      const result = await call<Capabilities & { schemaVersion: number }>("GET", "/api/v1/manage");
      if (active) setCaps(result.ok && result.data.schemaVersion === 1 ? result.data : null);
    })();
    return () => {
      active = false;
    };
  }, [enabled]);
  return caps;
}

export function useImages(refresh = 0) {
  const [images, setImages] = useState<ImageInfo[] | null>(null);
  const [disk, setDisk] = useState<{ total: number; free: number } | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    void (async () => {
      const result = await call<{ images: ImageInfo[]; disk: { total: number; free: number } | null }>("GET", "/api/v1/images");
      if (!active) return;
      setFailed(!result.ok);
      if (!result.ok) return;
      setImages(result.data.images);
      setDisk(result.data.disk);
    })();
    return () => {
      active = false;
    };
  }, [refresh]);
  return { images, disk, failed };
}
