import { useRef, useState } from "react";
import { Confirm } from "./Confirm";
import { Bar } from "./charts";
import { bytes, percent } from "./format";
import { Icon } from "./Icon";
import { t, fmt, locale } from "./i18n";
import { manageError, useImages, useManage, type ImageInfo } from "./manageApi";
import { call } from "./manageApi";
import { useCan } from "./session";
import { Notice, PageHeader } from "./ui";
import { Outcome, type Report } from "./toast";
import "./manage.css";

const stamp = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short", hour12: false });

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
          error = JSON.parse(request.responseText).error ?? "failed";
        } catch {
          error = "failed";
        }
      }
      resolve(error);
    };
    request.send(file);
  });
}

/** How many images there are, how many machines hold on to, and what they take of the volume. */
function Stats({ images, disk }: { images: ImageInfo[]; disk: { total: number; free: number } | null }) {
  const size = images.reduce((sum, i) => sum + i.sizeBytes, 0);
  const share = disk?.total ? (100 * size) / disk.total : null;
  return (
    <dl className="summary image-stats">
      <div>
        <dt>{t.imgTotal}</dt>
        <dd>{images.length}</dd>
      </div>
      <div>
        <dt>{t.imgInUseCount}</dt>
        <dd>{images.filter((i) => i.usedBy.length > 0).length}</dd>
      </div>
      <div>
        <dt>{t.imgShare}</dt>
        <dd>{share === null ? "—" : share > 0 && share < 0.1 ? "<0.1%" : percent(share)}</dd>
        {share !== null && disk && (
          <dd className="share">
            <Bar label={t.imgShare} percent={share} />
            <small>{fmt(t.imgShareDetail, { size: bytes(size), total: bytes(disk.total), free: bytes(disk.free) })}</small>
          </dd>
        )}
      </div>
    </dl>
  );
}

export function Images() {
  const caps = useManage();
  const mayManage = useCan("vms", "manage");
  const [revision, setRevision] = useState(0);
  const { images, disk, failed } = useImages(revision);
  const [over, setOver] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const [sending, setSending] = useState<{ name: string; done: number; total: number } | null>(null);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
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
      {images && <Stats images={images} disk={disk} />}
      {caps && mayManage && (
        <section className="card images-card" aria-labelledby="img-upload-title">
          <div className="listHead">
            <h2 id="img-upload-title">{t.imgUpload}</h2>
          </div>
          <div className="form-body">
            <label
              className={"dropzone" + (over ? " over" : "") + (sending ? " busy" : "")}
              onDragOver={(e) => {
                e.preventDefault();
                setOver(true);
              }}
              onDragLeave={() => setOver(false)}
              onDrop={(e) => {
                e.preventDefault();
                setOver(false);
                const file = e.dataTransfer.files[0];
                if (file && !sending) void send(file);
              }}
            >
              <input
                ref={input}
                className="sr-only"
                type="file"
                accept=".iso"
                aria-label={t.imgPick}
                disabled={!!sending}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  if (file) void send(file);
                }}
              />
              <Icon name="up" />
              <span className="button primary">{t.imgChoose}</span>
              <span>{t.imgDrop}</span>
            </label>
            <small>{fmt(t.imgHint, { size: bytes(caps.maxImageBytes) })}</small>
            {sending && (
              <div className="progress">
                <progress max={sending.total} value={sending.done} aria-label={t.imgUploading + " " + sending.name} />
                <small>
                  {sending.name} · {bytes(sending.done)} / {bytes(sending.total)}
                </small>
              </div>
            )}
            <Outcome report={message} className="result" />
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
                {mayManage && (
                  <th scope="col">
                    <span className="sr-only">{t.actions}</span>
                  </th>
                )}
              </tr>
            </thead>
            <tbody>
              {images.map((image) => (
                <tr key={image.name}>
                  <th scope="row" data-label={t.imgName}>
                    {image.name}
                    {(image.guest || image.family === "windows") && (
                      <small className="img-guess">
                        {image.guest
                          ? fmt(t.imgDetected, { name: caps?.guestTable.find((g) => g.id === image.guest)?.name ?? image.guest })
                          : t.imgDetectedWindows}
                      </small>
                    )}
                  </th>
                  <td data-label={t.imgSize}>{bytes(image.sizeBytes)}</td>
                  <td data-label={t.imgModified}>{stamp.format(new Date(image.modified))}</td>
                  <td data-label={t.imgUsedBy}>{image.usedBy.length ? image.usedBy.join(t.listSeparator) : "—"}</td>
                  {mayManage && (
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
                  )}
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
