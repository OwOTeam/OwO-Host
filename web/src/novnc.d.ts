// The part of noVNC's RFB client the console page uses; the package ships no types.
declare module "@novnc/novnc" {
  export default class RFB extends EventTarget {
    constructor(target: HTMLElement, url: string, options?: { shared?: boolean; wsProtocols?: string[] });
    // Not part of noVNC's API: consoleClient adjusts these, so check it when noVNC is updated.
    static messages: { clientEncodings(socket: unknown, encodings: number[]): void };
    static cursors: { dot: { rgbaPixels: Uint8Array; w: number; h: number; hotx: number; hoty: number } };
    _FBU: { encoding: number };
    _handleRect(): boolean;
    showDotCursor: boolean;
    scaleViewport: boolean;
    background: string;
    sendCtrlAltDel(): void;
    sendKey(keysym: number, code: string, down: boolean): void;
    disconnect(): void;
    focus(): void;
  }
}
