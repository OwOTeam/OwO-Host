/** noVNC as the console uses it, adjusted to VMware's VNC server. */
import RFB from "@novnc/novnc";

// VMware passes the mouse on only to a client that says it understands QEMU's "pointer type" message,
// which noVNC does not announce. The message carries nothing and is skipped should it come.
const pointerType = -257;

const announce = RFB.messages.clientEncodings;
RFB.messages.clientEncodings = (socket, encodings) => announce(socket, [...encodings, pointerType]);

const rectangle = RFB.prototype._handleRect;
RFB.prototype._handleRect = function () {
  return this._FBU.encoding === pointerType || rectangle.call(this);
};

// Shown where VMware sends an empty pointer shape. noVNC's own dot of 3 × 3 pixels is hard to find.
const size = 7;
const middle = 3;
const dot = new Uint8Array(size * size * 4);
for (let y = 0; y < size; y++) {
  for (let x = 0; x < size; x++) {
    const distance = Math.hypot(x - middle, y - middle);
    if (distance <= 3.5) dot.set(distance <= 2 ? [0, 0, 0, 255] : [255, 255, 255, 255], (y * size + x) * 4);
  }
}
RFB.cursors.dot = { rgbaPixels: dot, w: size, h: size, hotx: middle, hoty: middle };

export default RFB;
