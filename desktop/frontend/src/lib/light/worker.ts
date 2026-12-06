/* Light worker: pixels in, light out. Receives {id, pixels} (RGBA bytes of a 64x64 copy) or {id, bitmap}. */
import { extractLight } from './extract';

self.onmessage = (e: MessageEvent<{ id: number; pixels?: Uint8ClampedArray; bitmap?: ImageBitmap }>) => {
  const { id, pixels, bitmap } = e.data;
  let px = pixels;
  if (!px && bitmap) {
    const cv = new OffscreenCanvas(64, 64), cx = cv.getContext('2d', { willReadFrequently: true });
    cx?.drawImage(bitmap, 0, 0, 64, 64);
    bitmap.close();
    px = cx?.getImageData(0, 0, 64, 64).data;
  }
  (self as unknown as Worker).postMessage({ id, light: px ? extractLight(px) : null });
};
