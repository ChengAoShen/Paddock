// The canvas's layout in the background (CONCEPTS §3 自动布局): a Web
// Worker running canvas_layout.ts, so a hundred agents never block a frame.

import { layout, type LayoutInput } from "./canvas_layout";

self.onmessage = (e: MessageEvent<{ id: number; inp: LayoutInput; prev?: Set<string> }>) => {
  const { id, inp, prev } = e.data;
  try {
    (self as unknown as Worker).postMessage({ id, L: layout(inp, prev) });
  } catch (err) {
    (self as unknown as Worker).postMessage({ id, error: String(err) });
  }
};
