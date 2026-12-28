const form = document.querySelector("form");
const fields = form.elements;
const result = document.querySelector("#result");
const error = document.querySelector("[role=alert]");
const manual = document.querySelector("#manual");
let revision = 0;
const roster = document.querySelector("#roster");
const launch = document.querySelector("#launch");
let approved;
const recent = document.querySelector("#recent");
try {
  const lastID = localStorage.getItem("hemapulse.latest");
  if (lastID) {
    recent.hidden = false;
    recent.querySelector("a").href = "/web/event.html?id=" + encodeURIComponent(lastID) + "&edit=1";
    recent.querySelector("a").textContent = "Вернуться к последнему турниру →";
  }
} catch {
  document.querySelector("#roster-note").textContent = "Для создания турнира разрешите хранение данных в браузере.";
}

function names() {
  return roster.value.split(/\r?\n/).map(line => line.trim()).filter(Boolean);
}

roster.addEventListener("input", () => {
  const count = names().length;
  fields.participants.readOnly = count > 0;
  if (count) fields.participants.value = count;
});

function updateFields() {
  const round = fields.format.value === "round" ||
    (fields.format.value === "auto" && fields.participants.valueAsNumber < 8);
  form.querySelector("fieldset").disabled = round;
  const percent = fields.quota.value === "percent";
  manual.hidden = fields.quota.value === "auto";
  fields.value.disabled = manual.hidden;
  fields.value.max = percent ? 100 : 119;
  manual.querySelector("span").textContent = percent
    ? "Процент выхода (округление вверх)" : "Количество мест";
  approved = null;
  revision++;
  result.hidden = true;
  error.hidden = true;
}

function render(plan, settings) {
  const list = names();
  approved = { settings, names: list };
  launch.hidden = !list.length;
  document.querySelector("#seed-help").textContent = list.length
    ? "Проверьте состав перед созданием турнира."
    : "Числа обозначают позиции посева. Чтобы провести бои, вставьте список участников и повторите расчёт.";
  const round = plan.format === "round";
  document.querySelector("#format").textContent = round ? "Круговая система" : "Пулы и плей-офф";
  document.querySelector("#fights").textContent = plan.poolFights;
  document.querySelector("#qualified").textContent = plan.qualified || "—";
  document.querySelector("#total").textContent = plan.total;
  document.querySelector("#note").textContent = round
    ? "Итоговые места по результатам одной группы."
    : "Размер сетки — " + plan.bracket + ". Свободных позиций — " +
      (plan.bracket - plan.qualified) + ". Включён бой за бронзу.";
  const pools = document.querySelector("#pools");
  pools.replaceChildren();
  plan.seeds.forEach((seeds, index) => {
    const row = document.createElement("div");
    const title = document.createElement("strong");
    title.textContent = "Пул " + (index + 1);
    row.append(title, seeds.map(seed => list[seed - 1] || seed).join("   ·   "));
    pools.append(row);
  });
  result.hidden = false;
}

async function calculate() {
  fields.participants.readOnly = names().length > 0;
  updateFields();
  if (!form.reportValidity()) return;
  const current = revision;
  const values = Object.fromEntries(new FormData(form));
  const settings = { seeding: "snake", quota: "auto", ...values };
  for (const key of ["participants", "pools", "value"]) {
    settings[key] = Number(values[key] || 0);
  }
  try {
    const response = await fetch("/api/v1/preview", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(settings),
    });
    const data = await response.json();
    if (revision !== current) return;
    if (response.ok) {
      render(data, settings);
      return;
    }
    error.textContent = data.error;
  } catch {
    if (revision !== current) return;
    error.textContent = "Сервер недоступен. Повторите расчёт.";
  }
  error.hidden = false;
}

form.addEventListener("input", updateFields);
form.addEventListener("submit", event => {
  event.preventDefault();
  calculate();
});
form.addEventListener("reset", () => queueMicrotask(calculate));
calculate();

launch.addEventListener("submit", async event => {
  event.preventDefault();
  if (!approved) return;
  const submit = launch.querySelector("button");
  const input = Object.fromEntries(new FormData(launch));
  input.seconds = Number(input.seconds);
  input.rings = Number(input.rings);
  submit.disabled = true;
  error.hidden = true;
  try {
    // Fail before submitting the roster if the browser blocks storage.
    localStorage.setItem("hemapulse.storage-check", "ok");
    localStorage.removeItem("hemapulse.storage-check");
    const response = await fetch("/api/v1/events", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...approved, ...input }),
    });
    const data = await response.json();
    if (response.ok) {
      localStorage.setItem("hemapulse.event." + data.id, data.key);
      localStorage.setItem("hemapulse.latest", data.id);
      location.assign("/web/event.html?id=" + data.id + "&edit=1");
      return;
    }
    error.textContent = data.error;
  } catch {
    error.textContent = "Проверьте связь с сервером и доступ к хранилищу браузера.";
  } finally {
    submit.disabled = false;
  }
  error.hidden = false;
  error.scrollIntoView({ block: "nearest" });
});
