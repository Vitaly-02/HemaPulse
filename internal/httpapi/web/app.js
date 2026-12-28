const form = document.querySelector("form");
const fields = form.elements;
const result = document.querySelector("#result");
const error = document.querySelector("[role=alert]");
const manual = document.querySelector("#manual");
let revision = 0;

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
  revision++;
  result.hidden = true;
  error.hidden = true;
}

function render(plan) {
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
    row.append(title, seeds.join("   ·   "));
    pools.append(row);
  });
  result.hidden = false;
}

async function calculate() {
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
      render(data);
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
