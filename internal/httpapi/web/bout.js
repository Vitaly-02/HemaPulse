const find = selector => document.querySelector(selector);
const setup = find("#setup");
const form = find("form");
const alertBox = find("[role=alert]");
const timer = find("#timer");
const params = new URLSearchParams(location.search);
const id = params.get("id");
const ring = params.get("ring");
const tournament = params.get("event");
const endpoint = "/api/v1/bouts";
const url = endpoint + "/" + encodeURIComponent(id);
const keyName = "hemapulse.bout." + id;
const station = !id && tournament && ring;
const stationURL = "/api/v1/events/" + encodeURIComponent(tournament) + "/rings/" + encodeURIComponent(ring);
let stationNumber = 0;
let lostAccess = false;
let key;
let state;
let received;
let pending = null;
const resend = find("#resend");
let connected = false;

function message(text) {
  alertBox.textContent = text;
  alertBox.hidden = !text;
}

async function request(path, options = {}) {
  const response = await fetch(path, { signal: AbortSignal.timeout(14000), ...options });
  const body = await response.json();
  if (!response.ok) {
    const error = new Error(body.error);
    error.status = response.status;
    throw error;
  }
  return body;
}

form.addEventListener("submit", async event => {
  event.preventDefault();
  const values = Object.fromEntries(new FormData(form));
  values.seconds = Number(values.seconds);
  const submit = form.querySelector("button");
  submit.disabled = true;
  try {
    const created = await request(endpoint, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(values),
    });
    localStorage.setItem("hemapulse.bout." + created.id, created.key);
    location.assign("?id=" + created.id + "&edit=1");
  } catch (error) {
    message(error.status ? error.message : "Проверьте связь и доступ к хранилищу браузера.");
    submit.disabled = false;
  }
});

const counters = [];
for (const side of ["red", "blue"]) {
  const panel = find("." + side);
  const title = panel.querySelector("small").textContent;
  for (const [field, label] of [["yellow", "Жёлтые карточки"], ["red", "Красные карточки"], ["protests", "Протесты"]]) {
    const row = find("#counter").content.firstElementChild.cloneNode(true);
    row.classList.add(field + "-stat");
    row.querySelector("span").textContent = label;
    const minus = row.querySelector("button");
    const plus = row.querySelector("button:last-child");
    minus.dataset.action = side + "." + field + "-";
    plus.dataset.action = side + "." + field + "+";
    minus.setAttribute("aria-label", title + " · " + label + " · уменьшить");
    plus.setAttribute("aria-label", title + " · " + label + " · увеличить");
    counters.push({ side, field, value: row.querySelector("b"), minus });
    panel.append(row);
  }
}

let shown, drawn, online, saving;
function tick() {
  const running = Boolean(state.deadlineMs);
  const seconds = Math.ceil(live.remaining(state, received) / 1000);
  if (seconds === shown && state === drawn && connected === online && pending === saving) return;
  shown = seconds;
  drawn = state;
  online = connected;
  saving = pending;
  const digits = n => String(n).padStart(2, "0");
  find("time").textContent = digits(Math.floor(seconds / 60)) + ":" + digits(seconds % 60);
  find("#status").textContent = state.finished ? "Завершён" :
    !seconds ? "Время вышло" : running ? "Идёт бой" : "Остановлен";
  timer.textContent = running ? "Пауза" : "Старт";
  timer.dataset.action = running ? "pause" : "start";
  timer.disabled = !seconds || pending || !connected;
  find('[data-action="time-"]').disabled = !seconds || pending || !connected;
}

function controls() {
  resend.hidden = !pending?.uncertain || !key;
  resend.disabled = !connected;
  find("#connection").textContent = !connected ? "Связь потеряна · восстановление…" :
    pending?.uncertain ? "Нужно проверить счёт" : pending ? "Сохранение…" : "Синхронизировано";
  for (const button of document.querySelectorAll("[data-action]")) {
    const action = button.dataset.action;
    button.disabled = pending || !connected ||
      (action === "red-" && !state.redScore) || (action === "blue-" && !state.blueScore);
  }
  for (const { side, field, value, minus } of counters) {
    const count = state[side + "Counters"][field];
    value.textContent = count;
    minus.disabled = !count || pending || !connected;
  }
  tick();
}

function render(next) {
  if (state && next.version < state.version) return;
  if (state && next.version === state.version && next.deadlineMs && state.deadlineMs === 0) return;
  // Either POST or the live feed can acknowledge the same committed operation.
  if (pending && next.version > pending.version) {
    const ours = next.commandId === pending.commandId && next.version === pending.version + 1;
    pending = null;
    if (ours) {
      delete alertBox.dataset.checkScore;
      message("");
    } else {
      alertBox.dataset.checkScore = "1";
      message("Протокол изменился на другом пульте. Сверьте результат перед продолжением.");
    }
  }
  connected = true;
  state = next;
  received = performance.now();
  find("#board").hidden = false;
  find("#mode").textContent = (key ? "Пульт секретаря" : "Табло") +
    (state.revisions ? " · Счёт исправлен" : "");
  find("nav").hidden = !key;
  for (const field of ["red", "redScore", "blue", "blueScore"]) {
    find("#" + field).textContent = state[field];
  }
  for (const el of document.querySelectorAll(".controls, .stepper button, #timer, [data-action=finish]")) {
    el.hidden = !key || state.finished;
  }
  controls();
}

find("#board").addEventListener("click", async event => {
  const action = event.target.dataset.action;
  if (!state || !action || pending || !connected || !key || state.finished) return;
  if (action === "finish" && state.knockout && state.redScore === state.blueScore) {
    message("Для плей-офф нужен победитель. Проведите дополнительный обмен.");
    return;
  }
  if (action === "finish" && !confirm("Завершить бой со счётом " +
    state.redScore + " : " + state.blueScore + "? Результат будет зафиксирован.")) return;
  const assigned = stationNumber;
  const nonce = new Uint8Array(16);
  crypto.getRandomValues(nonce);
  const commandId = Array.from(nonce, n => n.toString(16).padStart(2, "0")).join("");
  const input = {
    action, commandId, version: state.version, inputMs: live.inputTime(),
    number: station ? assigned : undefined,
  };
  await transmit({ commandId, version: state.version, assigned, body: JSON.stringify(input) });
});

resend.addEventListener("click", () => {
  if (pending?.uncertain && connected && key && state?.version === pending.version &&
      stationNumber === pending.assigned) transmit(pending);
});

async function transmit(command) {
  command.uncertain = false;
  pending = command;
  delete alertBox.dataset.checkScore;
  message("");
  controls();
  try {
    const reply = await request((station ? stationURL : url) + "/commands", {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: "Bearer " + key },
      body: command.body,
      signal: AbortSignal.timeout(4500),
    });
    if (pending !== command) return; // A stream frame may already have released the desk.
    if (reply.version <= command.version) {
      throw new Error("Сервер не подтвердил новую версию протокола.");
    }
    render(reply);
  } catch (error) {
    if (pending !== command) return;
    alertBox.dataset.checkScore = "1";
    if (error.status && error.status < 500) {
      pending = null;
      message(error.status === 409
        ? "Счёт уже изменился или назначен другой бой. Проверьте протокол перед продолжением."
        : error.message);
    } else {
      command.uncertain = true;
      message("Команда не подтверждена. Сверьте счёт. Повторить можно только эту же команду.");
    }
    if (error.status === 403) {
      lostAccess = true;
      key = null;
      message("Доступ к пульту отозван. Запросите у организатора новую ссылку.");
      render(state);
      return;
    }
    const before = state;
    try {
      const latest = await request(station ? stationURL : url);
      if (before !== state) return;
      if (station) displayRing(latest);
      else render(latest);
    } catch {
      if (state === before) connected = false;
    }
  } finally {
    if (state) controls();
  }
}

function displayRing(display) {
  const title = display.title + " · Ристалище №" + display.ring;
  document.title = title;
  find("#ring-title").hidden = false;
  find("#ring-title").textContent = title + (display.number ? " · Бой №" + display.number : "");
  find("#waiting").hidden = Boolean(display.state);
  if (stationNumber !== display.number) {
    stationNumber = display.number;
    pending = null;
    resend.hidden = true;
    delete alertBox.dataset.checkScore;
    state = null; // Protocol versions restart at one when the next pair is called.
  }
  if (display.state) {
    render(display.state);
    if (state.finished) find("#status").textContent = "Итог боя";
  } else {
    find("#board").hidden = true;
  }
}

if (station) {
  const publicURL = new URL(location.href);
  publicURL.hash = "";
  publicURL.searchParams.delete("desk");
  find("#share").href = publicURL.href;
  find("#back").hidden = true;
  if (params.has("desk")) {
    const token = location.hash.slice(1);
    history.replaceState(null, "", location.pathname + location.search);
    const storageKey = "hemapulse.desk." + tournament + "." + ring;
    try {
      if (token) localStorage.setItem(storageKey, token);
      key = token || localStorage.getItem(storageKey);
    } catch {
      key = token;
    }
    lostAccess = !key;
    if (!key) message("Откройте личную ссылку, выданную организатором.");
  }
} else if (!id) {
  setup.hidden = false;
} else {
  if (params.has("edit")) {
    const eventID = params.get("event");
    if (eventID) {
      key = localStorage.getItem("hemapulse.event." + eventID);
      find("#back").textContent = "К расписанию";
      const back = find("#back");
      back.href = "/web/event.html?id=" + encodeURIComponent(eventID) + "&edit=1" + location.hash;
      if (params.has("match")) {
        const target = new URL(back.href);
        target.searchParams.set("match", params.get("match"));
        back.href = target.href;
      }
    } else {
      key = localStorage.getItem(keyName);
    }
    if (!key) message("Ключ секретаря отсутствует в этом браузере. Открыто зрительское табло.");
  }
  find("#share").href = "?id=" + encodeURIComponent(id);
  if (tournament && Number(ring) > 0) {
    find("#share").href = "?event=" + encodeURIComponent(tournament) + "&ring=" + encodeURIComponent(ring);
    find("#share").textContent = "Табло ристалища №" + ring + " ↗";
    const returnURL = new URL(find("#back").href);
    returnURL.searchParams.set("ring", ring);
    find("#back").href = returnURL.href;
  }
}

if (station || id) {
  find("#broadcast").hidden = false;
  const screen = find("#fullscreen");
  screen.hidden = !document.fullscreenEnabled;
  screen.addEventListener("click", async () => {
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else await document.documentElement.requestFullscreen();
    } catch {
      message("Браузер заблокировал полноэкранный режим. Попробуйте F11.");
    }
  });
  document.addEventListener("fullscreenchange", () => {
    screen.textContent = document.fullscreenElement ? "Свернуть ↙" : "Во весь экран ⛶";
  });
  document.body.classList.toggle("audience", !key);
  setInterval(() => { if (state && !state.finished) tick(); }, 25);
  live.follow(station ? stationURL : url, Boolean(station), snapshot => {
    if (station) displayRing(snapshot);
    else render(snapshot);
    if (!lostAccess && !alertBox.dataset.checkScore && !(params.has("edit") && !key)) message("");
  }, text => {
    connected = false;
    if (state) controls();
    message(text);
  });
}
