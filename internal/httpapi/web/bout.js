const find = selector => document.querySelector(selector);
const setup = find("#setup");
const form = find("form");
const alertBox = find("[role=alert]");
const timer = find("#timer");
const params = new URLSearchParams(location.search);
const id = params.get("id");
const endpoint = "/api/v1/bouts";
const url = endpoint + "/" + encodeURIComponent(id);
const keyName = "hemapulse.bout." + id;
let key;
let state;
let received;
let pending = false;
let connected = false;

function message(text) {
  alertBox.textContent = text;
  alertBox.hidden = !text;
}

async function request(path, options = {}) {
  const response = await fetch(path, { ...options, signal: AbortSignal.timeout(14000) });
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

function tick() {
  const running = Boolean(state.deadlineMs);
  const elapsed = running ? performance.now() - received : 0;
  const seconds = Math.max(0, Math.ceil((state.remainingMs - elapsed) / 1000));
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
  find("#connection").textContent = !connected ? "Связь потеряна · восстановление…" :
    pending ? "Сохранение…" : "Синхронизировано";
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

async function watch() {
  while (true) {
    try {
      if (state?.finished) {
        await new Promise(resolve => setTimeout(resolve, 12000));
        if (document.hidden) continue;
        render(await request(url));
      } else {
        render(await request(url + (state ? "?after=" + state.version : "")));
      }
    } catch (error) {
      connected = false;
      if (state) controls();
      if (error.status === 404) {
        message(error.message);
        return;
      }
      if (!state) message("Нет связи с табло. Повторяем подключение…");
      await new Promise(resolve => setTimeout(resolve, 1500));
      if (!state) message("");
    }
  }
}

find("#board").addEventListener("click", async event => {
  const action = event.target.dataset.action;
  if (!action || pending || !connected || !key || state.finished) return;
  if (action === "finish" && state.knockout && state.redScore === state.blueScore) {
    message("Для плей-офф нужен победитель. Проведите дополнительный обмен.");
    return;
  }
  if (action === "finish" && !confirm("Завершить бой со счётом " +
    state.redScore + " : " + state.blueScore + "? Результат будет зафиксирован.")) return;
  const body = JSON.stringify({ action, version: state.version });
  pending = true;
  message("");
  controls();
  try {
    render(await request(url + "/commands", {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: "Bearer " + key },
      body,
    }));
  } catch (error) {
    message(error.status ? error.message : "Ответ не получен. Проверьте счёт перед следующим действием.");
    try {
      render(await request(url));
    } catch {
      connected = false;
    }
  } finally {
    pending = false;
    controls();
  }
});

if (!id) {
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
  setInterval(() => { if (state && !state.finished) tick(); }, 100);
  watch();
}
