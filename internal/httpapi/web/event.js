const find = selector => document.querySelector(selector);
const params = new URLSearchParams(location.search);
const id = params.get("id");
const url = "/api/v1/events/" + encodeURIComponent(id);
let key;
if (params.has("edit")) {
  try {
    key = localStorage.getItem("hemapulse.event." + id);
  } catch {
    key = null;
  }
}
const selector = find("#pool");
const alertBox = find("[role=alert]");
let current;
let ringState;
let loading = false;
let opening = false;
let timeout;
let returnTarget = location.hash === "#playoff" ? params.get("match") : null;

function message(text) {
  alertBox.hidden = !text;
  alertBox.textContent = text;
}

function element(tag, text) {
  const node = document.createElement(tag);
  node.textContent = text;
  return node;
}

function showPool() {
  if (!current) return;
  const pool = current.pools[selector.selectedIndex];
  const name = seed => current.names[seed - 1];
  find("#participants").textContent = pool.seeds.map(name).join(" · ");
  const rows = document.createDocumentFragment();
  let round = 0;
  for (const match of pool.matches) {
    if (round !== match.round) {
      round = match.round;
      rows.append(element("h3", "Тур " + round));
    }
    rows.append(matchRow(match));
  }
  find("#matches").replaceChildren(rows);
}

function matchRow(match) {
  const row = element("div", "");
  row.className = "match";
  row.id = "match-" + match.number;
  const pair = element("div", "");
  const source = match.bronze ? "Проигравший №" : "Победитель №";
  const name = side => match[side] ? current.names[match[side] - 1] : source + match[side + "From"];
  const red = element("span", name("red"));
  const blue = element("span", name("blue"));
  if (match.finished && match.redScore !== match.blueScore) {
    const winner = match.redScore > match.blueScore ? red : blue;
    winner.append(element("small", "Победа"));
  }
  pair.append(red, blue);
  row.append(pair);
  if (match.id) {
    const result = element("strong", match.redScore + " : " + match.blueScore);
    result.append(element("small", match.finished ? "Завершён" : "Открыт"));
    row.append(result);
  }
  const assigned = ringState.active.get(match.number);
  const occupied = ringState.busy.get(match.red) || ringState.busy.get(match.blue);
  if (assigned) row.append(element("small", "Ристалище №" + assigned));
  if (!match.id && occupied) {
    row.append(element("small", "Боец занят · №" + occupied));
  } else if (!match.red || !match.blue) {
    row.append(element("small", "Ожидает результат"));
  } else if (key && !match.finished) {
    const open = element("button", match.id ? "Продолжить" : "К бою");
    open.dataset.match = match.number;
    if (assigned) open.dataset.ring = assigned;
    open.dataset.red = match.red;
    open.dataset.blue = match.blue;
    row.append(open);
  } else if (match.id) {
    const link = element("a", match.finished ? "Протокол" : "Табло");
    link.href = "/web/bout.html?id=" + match.id;
    link.target = "_blank";
    link.rel = "noopener";
    row.append(link);
  } else {
    row.append(element("small", "В очереди"));
  }
  if (match.revisions) row.append(element("small", "Исправлений: " + match.revisions));
  if (key && match.finished) {
    const edit = element("button", "Исправить счёт");
    edit.setAttribute("aria-label", "Исправить счёт боя №" + match.number);
    edit.type = "button";
    edit.className = "edit-score";
    edit.addEventListener("click", () => editScore(match));
    row.append(edit);
  }
  return row;
}

function render(view) {
  if (!current) {
    find("h1").textContent = view.title;
    document.title = view.title + " · HemaPulse";
    find("#public").hidden = !key;
    find("#all-screens").href = "/web/screens.html?event=" + encodeURIComponent(id);
    find("#public").href = "?id=" + encodeURIComponent(id) + location.hash;
    view.pools.forEach((pool, i) => {
      selector.add(new Option("Пул " + (i + 1) + " · " + pool.seeds.length + " бойцов", i));
    });
    selector.value = String(Number(location.hash.slice(1)) || 0);
    if (selector.selectedIndex < 0) selector.selectedIndex = 0;
    find("#schedule").hidden = false;
  }
  find("#progress").textContent = "Пулы · завершено " + view.finished + " из " + view.total +
    " · Время боя " + view.seconds + " с";
  const complete = view.finished === view.total;
  const summary = find("#summary");
  summary.textContent = complete ? "Все бои в пулах проведены." : "Учтены только завершённые бои.";
  if (view.qualified) summary.textContent += " Мест в плей-офф — " + view.qualified + ".";
  if (complete && view.qualified && !view.playoff && !key) {
    summary.textContent += " Ожидается утверждение посева.";
  }
  if (complete && view.qualified && !view.playoff) {
    summary.textContent += view.cutTie
      ? " На границе отбора равенство. Жёлтым отмечены бойцы, между которыми нужно определить выход."
      : " Зелёным отмечены проходные места.";
  }
  const cutoff = view.standings[view.qualified - 1]?.place;
  const rows = document.createDocumentFragment();
  for (const s of view.standings) {
    const row = document.createElement("tr");
    if (view.playoff) {
      if (view.playoff.seeds.includes(s.seed)) row.className = "qualified";
    } else if (complete && view.qualified && s.place <= cutoff) {
      row.className = view.cutTie && s.place === cutoff ? "tied" : "qualified";
    }
    for (const value of [s.played ? s.place : "—", view.names[s.seed - 1], s.played, s.wins, s.draws,
      s.for + " : " + s.against, s.for - s.against]) {
      row.append(element("td", value));
    }
    rows.append(row);
  }
  find("#classification").replaceChildren(rows);
  const firstDraw = !current?.playoff && view.playoff;
  current = view;
  ringState = showRings(view);
  showPool();
  showSeeding(view);
  showPlayoff(view);
  showResults(view);
  if (firstDraw && location.hash === "#playoff") {
    const target = returnTarget ? document.getElementById("match-" + returnTarget) : null;
    (target || find("#playoff")).scrollIntoView({ block: target ? "center" : "start" });
    returnTarget = null;
  }
}

async function refresh() {
  if (loading || opening || document.hidden) return;
  clearTimeout(timeout);
  loading = true;
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(10000) });
    const view = await response.json();
    if (!response.ok) {
      message(view.error);
      return;
    }
    if (!opening) {
      render(view);
      message(params.has("edit") && !key ? "В этом браузере нет ключа организатора. Открыта зрительская страница." : "");
    }
  } catch {
    message("Не удалось обновить результаты. Повторяем подключение…");
  } finally {
    loading = false;
    timeout = setTimeout(refresh, current?.results ? 15000 : 4000);
  }
}

find("#schedule").addEventListener("click", async event => {
  const number = event.target.dataset.match;
  if (!number || !key || opening) return;
  const ring = Number(event.target.dataset.ring || find("#ring-choice").value);
  const isPlayoff = Number(number) > current.total;
  const pool = current.pools.findIndex(group => group.matches.some(m => m.number === Number(number)));
  opening = true;
  event.target.disabled = true;
  try {
    const response = await fetch(url + "/matches/" + number, {
      method: "POST",
      headers: { Authorization: "Bearer " + key, "Content-Type": "application/json" },
      body: JSON.stringify({ ring, red: Number(event.target.dataset.red), blue: Number(event.target.dataset.blue) }),
      signal: AbortSignal.timeout(10000),
    });
    const fight = await response.json();
    if (!response.ok) {
      message(fight.error);
      alertBox.scrollIntoView({ block: "nearest" });
      return;
    }
    const desk = new URL("/web/bout.html", location.origin);
    desk.search = new URLSearchParams({ id: fight.id, edit: 1, event: id, match: number, ring: fight.ring });
    desk.hash = isPlayoff ? "playoff" : String(pool);
    location.assign(desk.href);
  } catch {
    message("Проверьте соединение и откройте эту же встречу повторно.");
  } finally {
    opening = false;
    event.target.disabled = false;
  }
});

find("#ring-choice").addEventListener("change", event => {
  const page = new URL(location.href);
  page.searchParams.set("ring", event.target.value);
  history.replaceState(null, "", page.href);
});

selector.addEventListener("change", () => {
  history.replaceState(null, "", "#" + selector.value);
  find("#public").hash = location.hash;
  showPool();
});
setupDeskAccess();
find("#refresh").addEventListener("click", refresh);
window.addEventListener("pageshow", refresh);
document.addEventListener("visibilitychange", refresh);
refresh();
