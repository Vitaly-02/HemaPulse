// One downlink for both fixed protocols and permanent ring displays. Public
// snapshots contain no credentials. Commands still use authenticated POSTs.
const live = (() => {
  let offset;
  let sampling = false;
  let lastSample = -Infinity;
  let closed = false;
  let stream;
  let watchdog;
  let retry;
  let poll;
  let cursor = "";
  let status = "Подключение…";
  let sent;
  let arrived;

  const samples = [];
  let previous;
  let lastFrame;
  const stats = document.querySelector("#latency");

  function inputTime() {
    return offset === undefined ? undefined : Math.round(performance.now() + offset);
  }

  function measure(protocol, identity) {
    // A reconnect snapshot or a heartbeat is not a new score command.
    const prior = previous;
    previous = { identity, version: protocol?.version };
    if (!protocol || !prior || prior.identity !== identity) {
      lastFrame = null;
      stats.hidden = true;
      return;
    }
    if (prior.version === protocol.version) return;
    if (prior.version > protocol.version) {
      previous = prior;
      return;
    }
    lastFrame = protocol;
    if (!protocol.inputMs || offset === undefined || document.hidden) {
      stats.hidden = true;
      return;
    }
    requestAnimationFrame(() => {
      if (lastFrame !== protocol || document.hidden || !previous) return;
      const duration = inputTime() - protocol.inputMs;
      if (duration < 0 || duration > 30000) {
        stats.hidden = true;
        return;
      }
      samples.push(duration);
      if (samples.length > 100) samples.shift();
      const ordered = [...samples].sort((a, b) => a - b);
      const p95 = ordered[Math.ceil(ordered.length * 0.95) - 1];
      stats.textContent = "Пульт → кадр ≈ " + duration + " мс" +
        (samples.length >= 5 ? " · p95 " + p95 + " мс" : "");
      stats.title = "От принятия команды на пульте до начала кадра табло. Команд в выборке: " + samples.length;
      stats.hidden = false;
    });
  }

  function report() {
    const transit = offset === undefined || !sent ? "" :
      " · доставка ≈ " + Math.max(0, Math.round(arrived + offset - sent)) + " мс";
    document.querySelector("#live").textContent = status + transit;
  }

  // Map the server's wall clock onto a monotonic browser clock. Keep the
  // lowest-RTT sample so queuing in one probe doesn't move the countdown.
  async function synchronize() {
    if (sampling || closed) return;
    sampling = true;
    let best = Infinity;
    try {
      for (let i = 0; i < 3 && !closed; i++) {
        const before = performance.now();
        const response = await fetch("/api/v1/time", {
          cache: "no-store", signal: AbortSignal.timeout(2500),
        });
        const { nowMs } = await response.json();
        const after = performance.now();
        if (response.ok && Number.isFinite(nowMs) && after - before < best) {
          best = after - before;
          offset = nowMs - (before + after) / 2;
          lastSample = after;
          report();
        }
      }
    } catch {
      // The frame still carries remainingMs when a proxy blocks clock probes.
    } finally {
      sampling = false;
    }
  }

  function remaining(snapshot, received) {
    if (!snapshot.deadlineMs) return snapshot.remainingMs;
    const now = performance.now();
    return Math.max(0, offset === undefined ? snapshot.remainingMs - (now - received)
      : snapshot.deadlineMs - (now + offset));
  }

  function follow(path, station, show, disconnected) {
    function stop() {
      clearTimeout(watchdog);
      clearTimeout(retry);
      stream?.close();
      stream = null;
      poll?.abort();
      poll = null;
    }

    function accept(snapshot, mode, timestamp) {
      arrived = performance.now();
      sent = timestamp;
      status = mode;
      const protocol = station ? snapshot.state : snapshot;
      cursor = (station ? snapshot.number + ":" : "") + (protocol?.version || 0);
      show(snapshot);
      measure(protocol, station ? snapshot.number : path);
      report();
      if (arrived - lastSample > 30000) synchronize();
    }

    function offline(text) {
      status = "Связь потеряна";
      previous = null;
      stats.hidden = true;
      sent = null;
      report();
      disconnected(text);
    }

    async function fallback() {
      stop();
      cursor = "";
      previous = null;
      if (closed) return;
      const controller = new AbortController();
      poll = controller;
      const since = performance.now();
      while (!controller.signal.aborted) {
        try {
          const suffix = cursor ? "?after=" + cursor : "";
          const stopWaiting = setTimeout(() => controller.abort(), 14000);
          let response, body;
          try {
            response = await fetch(path + suffix, {
              cache: "no-store", signal: controller.signal,
            });
            body = await response.json();
          } finally {
            clearTimeout(stopWaiting);
          }
          if (closed || poll !== controller) return;
          if (!response.ok) {
            if ([400, 404, 422].includes(response.status)) {
              offline(body.error);
              return;
            }
            throw new Error(body.error);
          }
          accept(body, "Резервная связь", null);
          if ("EventSource" in window && performance.now() - since > 30000) {
            connect();
            return;
          }
        } catch {
          if (closed || poll !== controller) return;
          cursor = "";
          offline("Нет связи с сервером. Восстанавливаем подключение…");
          retry = setTimeout(connect, 1000);
          return;
        }
      }
    }

    function connect() {
      stop();
      previous = null;
      if (closed) return;
      if (!("EventSource" in window)) {
        fallback();
        return;
      }
      const source = new EventSource(path + "/stream");
      stream = source;
      // If an intermediary buffers the stream, switch to an outstanding GET.
      watchdog = setTimeout(fallback, 2200);
      source.onmessage = event => {
        if (stream !== source || source.readyState === EventSource.CLOSED) return;
        clearTimeout(watchdog);
        watchdog = setTimeout(() => {
          offline("Сервер не отвечает. Проверяем данные…");
          fallback();
        }, 10500);
        let frame;
        try {
          frame = JSON.parse(event.data);
        } catch {
          fallback();
          return;
        }
        accept(frame.snapshot, "В эфире", frame.sentMs);
      };
      source.onerror = () => {
        if (stream !== source || closed) return;
        offline("Поток прерван. Переподключаемся…");
        cursor = "";
        fallback();
      };
    }

    window.addEventListener("offline", () => {
      if (closed) return;
      stop();
      offline("Нет сети. Показаны последние подтверждённые данные.");
      retry = setTimeout(connect, 1000);
    });
    window.addEventListener("online", () => {
      if (closed) return;
      cursor = "";
      connect();
      synchronize();
    });
    window.addEventListener("pagehide", () => { closed = true; stop(); });
    window.addEventListener("pageshow", () => {
      if (closed) {
        closed = false;
        cursor = "";
        connect();
      }
    });
    document.addEventListener("visibilitychange", () => {
      if (document.hidden) {
        previous = null;
        stats.hidden = true;
      } else if (!closed) {
        synchronize();
        if (!stream || stream.readyState !== EventSource.OPEN) connect();
      }
    });
    connect();
    synchronize();
  }
  return { remaining, follow, inputTime };
})();
