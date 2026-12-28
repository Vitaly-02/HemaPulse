// Exercise the embedded browser transport with deterministic network and frame timings.
const { readFileSync } = require("node:fs");
const { runInNewContext } = require("node:vm");
const check = require("node:assert/strict");
const source = readFileSync("internal/httpapi/web/live.js", "utf8");

async function verify() {
  let now = 1000;
  let probes = 0;
  const listeners = {};
  const labels = { "#latency": { hidden: true }, "#live": {} };
  const events = [];
  const polls = [];
  const frames = [];
  const views = [];
  class Source {
    static OPEN = 1;
    static CLOSED = 2;
    constructor(path) {
      this.path = path;
      this.readyState = Source.OPEN;
      events.push(this);
    }
    close() { this.readyState = Source.CLOSED; }
    send(version, ms, number = 7) {
      const state = { version, inputMs: now + 100000 - ms };
      this.onmessage({ data: JSON.stringify({
        sentMs: now + 100000 - 8, snapshot: { number, state },
      }) });
    }
  }
  const listen = (event, fn) => { listeners[event] = fn; };
  const doc = { hidden: false, querySelector: name => labels[name], addEventListener: listen };
  const env = {
    performance: { now: () => now },
    document: doc,
    window: { EventSource: Source, addEventListener: listen },
    EventSource: Source, AbortSignal, AbortController,
    requestAnimationFrame: fn => frames.push(fn),
    setTimeout: () => 1, clearTimeout() {},
    fetch: async path => {
      if (path === "/api/v1/time") {
        const rtt = [40, 8, 90][probes++ % 3];
        const stamp = now + 100000 + rtt / 2;
        now += rtt;
        return { ok: true, json: async () => ({ nowMs: stamp }) };
      }
      polls.push(path);
      if (polls.length > 1) return new Promise(() => {});
      return { ok: true, json: async () => ({ number: 7, state: { version: 12 } }) };
    },
  };
  const transport = runInNewContext(source + "\nlive", env);
  transport.follow("/rings/2", true, snapshot => views.push(snapshot), () => {});
  // Drain microtasks from fetch() and response.json().
  const settle = async () => { for (let i = 0; i < 30; i++) await Promise.resolve(); };
  await settle();
  check.equal(probes, 3);
  check.equal(events[0].path, "/rings/2/stream");
  const frame = () => {
    now += 10;
    for (const draw of frames.splice(0)) draw();
  };
  events[0].send(5, 200);
  frame();
  check.equal(labels["#latency"].hidden, true);
  check.match(labels["#live"].textContent, /8 мс/);
  const started = now;
  const clock = { deadlineMs: now + 100000 + 2300, remainingMs: 2308 };
  now += 200;
  check.equal(transport.remaining(clock, started), 2100);
  check.equal(transport.remaining({ remainingMs: 500 }, started), 500);
  for (let version = 6; version <= 10; version++) {
    events[0].send(version, version);
    frame();
  }
  check.match(labels["#latency"].textContent, /20 мс.*p95 20 мс/);
  const saved = labels["#latency"].textContent;
  events[0].send(10, 500);
  frame();
  check.equal(labels["#latency"].textContent, saved);
  events[0].onerror();
  await settle();
  check.equal(polls[0], "/rings/2");
  check.equal(polls[1], "/rings/2?after=7:12");
  check.equal(labels["#latency"].hidden, true);
  listeners.pagehide();
  listeners.pageshow();
  check.equal(events.length, 2);
  check.equal(events[0].readyState, Source.CLOSED);
  const before = views.length;
  events[0].send(99, 5);
  events[1].send(14, 700);
  frame();
  check.equal(views.length, before + 1);
  check.equal(labels["#latency"].hidden, true);
  events[1].send(1, 100, 8);
  frame();
  check.equal(labels["#latency"].hidden, true);
  events[1].send(2, 15, 8);
  frame();
  check.match(labels["#latency"].textContent, /25 мс/);
  listeners.pagehide();
}
verify().catch(error => { console.error(error); process.exitCode = 1; });
