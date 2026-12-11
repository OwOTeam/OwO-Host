import { useRef, useState } from "react";
import { Confirm } from "./Confirm";
import { bytes } from "./format";
import { t, fmt } from "./i18n";
import { manageError, useImages, useManage, type ImageInfo } from "./manageApi";
import { call } from "./manageApi";
import { Notice, PageHeader } from "./ui";
import "./manage.css";

const stamp = new Intl.DateTimeFormat("zh-CN", { dateStyle: "short", timeStyle: "short", hour12: false });

/** Uploads with progress; fetch cannot report how much of a multi-gigabyte body has been sent. */
function upload(file: File, onProgress: (done: number) => void): Promise<string> {
  return new Promise((resolve) => {
    const request = new XMLHttpRequest();
    request.open("PUT", "/api/v1/images/" + encodeURIComponent(file.name));
    request.upload.onprogress = (e) => onProgress(e.loaded);
    request.onerror = () => resolve("apiError");
    request.onload = () => {
      let error = "";
      if (request.status !== 200) {
        try {
          error = JSON.parse(request.responseText).error ?? "apiError";
        } catch {
          error = "apiError";
        }
      }
      resolve(error);
    };
    request.send(file);
  });
}

export function Images() {
  const caps = useManage();
  const [revision, setRevision] = useState(0);
  const { images, failed } = useImages(revision);
  const input = useRef<HTMLInputElement>(null);
  const [sending, setSending] = useState<{ name: string; done: number; total: number } | null>(null);
  const [message, setMessage] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });
  const [removing, setRemoving] = useState<ImageInfo | null>(null);

  async function send(file: File) {
    if (caps && file.size > caps.maxImageBytes) {
      setMessage({ text: fmt(t.imgTooLarge, { size: bytes(caps.maxImageBytes) }), failed: true });
      return;
    }
    setSending({ name: file.name, done: 0, total: file.size });
    setMessage({ text: "", failed: false });
    const error = await upload(file, (done) => setSending((s) => s && { ...s, done }));
    setSending(null);
    if (error) setMessage({ text: file.name + " · " + manageError(error), failed: true });
    else setMessage({ text: fmt(t.imgUploaded, { name: file.name }), failed: false });
    if (input.current) input.current.value = "";
    setRevision((n) => n + 1);
  }

  async function remove(image: ImageInfo) {
    setRemoving(null);
    const result = await call("DELETE", "/api/v1/images/" + encodeURIComponent(image.name));
    setMessage(
      result.ok
        ? { text: fmt(t.imgRemoved, { name: image.name }), failed: false }
        : { text: image.name + " · " + manageError(result.error), failed: true },
    );
    setRevision((n) => n + 1);
  }

  return (
    <main id="images" tabIndex={-1}>
      <PageHeader title={t.images}>
        {caps && <small>{fmt(t.imgFolder, { dir: caps.imagesDir })}</small>}
      </PageHeader>
      {caps === null && <Notice>{t.imgUnavailable}</Notice>}
      {caps && (
        <section className="card images-card" aria-labelledby="img-upload-title">
          <div className="listHead">
            <h2 id="img-upload-title">{t.imgUpload}</h2>
          </div>
          <div className="form-body">
            <label className="field" htmlFor="img-file">
              {t.imgPick}
            </label>
            <input
              id="img-file"
              ref={input}
              type="file"
              accept=".iso"
              disabled={!!sending}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) void send(file);
              }}
            />
            <small>{fmt(t.imgHint, { size: bytes(caps.maxImageBytes) })}</small>
            {sending && (
              <div className="progress">
                <progress max={sending.total} value={sending.done} aria-label={t.imgUploading + " " + sending.name} />
                <small>
                  {sending.name} · {bytes(sending.done)} / {bytes(sending.total)}
                </small>
              </div>
            )}
            <div role="status" className={message.failed ? "result warn" : "result"}>
              {message.text}
            </div>
          </div>
        </section>
      )}
      <section className="card images-card" aria-labelledby="img-list-title">
        <div className="listHead">
          <h2 id="img-list-title">{t.imgLibrary}</h2>
        </div>
        {failed && !images ? (
          <Notice role="status">{t.imgLoadFailed}</Notice>
        ) : !images ? (
          <p className="empty">{t.collecting}</p>
        ) : images.length === 0 ? (
          <p className="empty">{t.imgEmpty}</p>
        ) : (
          <table className="images">
            <thead>
              <tr>
                <th scope="col">{t.imgName}</th>
                <th scope="col">{t.imgSize}</th>
                <th scope="col">{t.imgModified}</th>
                <th scope="col">{t.imgUsedBy}</th>
                <th scope="col">
                  <span className="sr-only">{t.actions}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {images.map((image) => (
                <tr key={image.name}>
                  <th scope="row" data-label={t.imgName}>
                    {image.name}
                  </th>
                  <td data-label={t.imgSize}>{bytes(image.sizeBytes)}</td>
                  <td data-label={t.imgModified}>{stamp.format(new Date(image.modified))}</td>
                  <td data-label={t.imgUsedBy}>{image.usedBy.length ? image.usedBy.join("、") : "—"}</td>
                  <td className="actions">
                    <button
                      type="button"
                      className="caution"
                      disabled={image.usedBy.length > 0}
                      title={image.usedBy.length ? t.imgInUse : undefined}
                      aria-label={t.imgRemove + " " + image.name}
                      onClick={() => setRemoving(image)}
                    >
                      {t.imgRemove}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      {removing && (
        <Confirm
          title={t.imgRemove + " · " + removing.name}
          label={t.imgRemove}
          onYes={() => void remove(removing)}
          onNo={() => setRemoving(null)}
        >
          <p>{t.imgRemoveBody}</p>
        </Confirm>
      )}
    </main>
  );
}
