// A token bucket: rate per second, bursts up to 2x.
export class Bucket {
  private tokens: number;
  private last: number;
  constructor(private rate: number, private burst = rate * 2) {
    this.tokens = burst;
    this.last = Date.now();
  }
  take(n = 1, now = Date.now()): boolean {
    this.tokens = Math.min(this.burst, this.tokens + ((now - this.last) / 1000) * this.rate);
    this.last = now;
    if (this.tokens < n) return false;
    this.tokens -= n;
    return true;
  }
}
