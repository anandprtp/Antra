/** Small LRU: Map keeps insertion order, so a hit is re-inserted at the end and the first key is the oldest. */
export class LRU<K, V> {
  private m = new Map<K, V>();
  constructor(private max: number) {}
  get(k: K): V | undefined {
    if (!this.m.has(k)) return undefined;
    const v = this.m.get(k) as V;
    this.m.delete(k); this.m.set(k, v);
    return v;
  }
  set(k: K, v: V): void {
    this.m.delete(k); this.m.set(k, v);
    if (this.m.size > this.max) this.m.delete(this.m.keys().next().value as K);
  }
  delete(k: K): void { this.m.delete(k); }
  get size(): number { return this.m.size; }
}
