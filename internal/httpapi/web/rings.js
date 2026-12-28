// The server suggests a queue and checks the chosen pair again at dispatch.
function showRings(view) {
  const panel = find("#rings");
  const target = find("#ring-choice");
  const byNumber = new Map();
  const active = new Map();
  const busy = new Map();
  for (const [index, pool] of view.pools.entries()) {
    for (const match of pool.matches) {
      byNumber.set(match.number, { match, stage: "Пул " + (index + 1) + " · тур " + match.round });
    }
  }
  for (const match of view.playoff?.matches || []) {
    const stage = match.bronze ? "За бронзу" : match.round === 2 ? "Финал" : "Плей-офф";
    byNumber.set(match.number, { match, stage });
  }
  if (!target.dataset.ready) {
    for (const ring of view.rings) {
      target.add(new Option("Ристалище №" + ring.number, ring.number));
    }
    target.value = params.get("ring") || "0";
    if (target.selectedIndex < 0) target.value = "0";
    target.dataset.ready = "1";
  }
  find("#assign-ring").hidden = !key || Boolean(view.results);
  const items = document.createDocumentFragment();
  for (const ring of view.rings) {
    const card = element("article", "");
    const heading = element("h3", "Ристалище №" + ring.number);
    const display = element("a", "Табло ↗");
    display.href = "/web/bout.html?event=" + encodeURIComponent(id) + "&ring=" + ring.number;
    display.target = "_blank";
    display.rel = "noopener";
    heading.append(display);
    card.append(heading);
    if (key) {
      const desk = element("button", "Доступ секретаря");
      desk.type = "button";
      desk.className = "desk-access";
      desk.dataset.access = ring.number;
      card.append(desk);
    }
    if (ring.active) {
      const match = byNumber.get(ring.active).match;
      active.set(match.number, ring.number);
      busy.set(match.red, ring.number);
      busy.set(match.blue, ring.number);
    }
    const numbers = [ring.active || ring.last, ...(ring.queue || [])];
    for (const [i, number] of numbers.entries()) {
      if (!number) {
        card.append(element("p", "Ристалище свободно"));
        continue;
      }
      const { match, stage } = byNumber.get(number);
      const row = element("div", "");
      row.className = "ring-pair";
      const names = view.names[match.red - 1] + " — " + view.names[match.blue - 1];
      const status = match.finished ? "Итог" : match.id ? "На ристалище" :
        i === 1 ? "На вызов" : "В резерве";
      row.append(element("small", status + " · №" + number + " · " + stage), element("span", names));
      if (match.id) row.append(element("strong", match.redScore + " : " + match.blueScore));
      if (key && ((match.id && !match.finished) || (i === 1 && !ring.active))) {
        const open = element("button", match.id ? "Пульт" : "Вызвать");
        open.dataset.match = number;
        open.dataset.red = match.red;
        open.dataset.blue = match.blue;
        open.dataset.ring = ring.number;
        open.type = "button";
        row.append(open);
      }
      card.append(row);
    }
    items.append(card);
  }
  panel.replaceChildren(items);
  return { busy, active };
}

function setupDeskAccess() {
  const deskDialog = find("#desk-dialog");
  const deskLink = find("#desk-link");
  let chosenDesk = 0;
  let changingDesk = false;

  find("#rings").addEventListener("click", event => {
    const ring = event.target.dataset.access;
    if (!ring || !key || changingDesk) return;
    chosenDesk = Number(ring);
    find("#desk-name").textContent = "Пульт ристалища №" + ring;
    find("#desk-status").textContent = "";
    find("#desk-output").hidden = true;
    deskDialog.showModal();
  });

  async function changeDesk(enabled) {
    if (changingDesk || !key) return;
    const question = enabled ?
      "Выдать новую ссылку секретарю? Предыдущая ссылка на этот пульт перестанет работать." :
      "Отозвать доступ секретаря к этому ристалищу?";
    if (!confirm(question)) return;
    changingDesk = true;
    const status = find("#desk-status");
    status.textContent = "Сохранение…";
    deskLink.value = "";
    find("#desk-output").hidden = true;
    deskDialog.querySelectorAll("button").forEach(button => { button.disabled = true; });
    try {
      const response = await fetch(url + "/rings/" + chosenDesk + "/desk", {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: "Bearer " + key },
        body: JSON.stringify({ enabled }),
        signal: AbortSignal.timeout(10000),
      });
      const data = await response.json();
      if (!response.ok) {
        status.textContent = data.error;
        return;
      }
      if (!enabled) {
        status.textContent = "Доступ отозван. Зрительское табло продолжает работать.";
        return;
      }
      const link = new URL("/web/bout.html", location.origin);
      link.search = new URLSearchParams({ event: id, ring: chosenDesk, desk: 1 });
      link.hash = data.token;
      deskLink.value = link.href;
      find("#desk-output").hidden = false;
      status.textContent = "Скопируйте ссылку до закрытия окна. Она даёт право менять счёт.";
      deskLink.select();
    } catch {
      status.textContent = "Ответ не получен. Повторите выдачу или отзыв доступа.";
    } finally {
      changingDesk = false;
      deskDialog.querySelectorAll("button").forEach(button => { button.disabled = false; });
    }
  }

  find("#issue-desk").addEventListener("click", () => changeDesk(true));
  find("#disable-desk").addEventListener("click", () => changeDesk(false));
  find("#close-desk").addEventListener("click", () => deskDialog.close());
  deskDialog.addEventListener("cancel", event => { if (changingDesk) event.preventDefault(); });
  deskDialog.addEventListener("close", () => { deskLink.value = ""; });
  find("#copy-desk").addEventListener("click", async () => {
    deskLink.select();
    try {
      await navigator.clipboard.writeText(deskLink.value);
      find("#desk-status").textContent = "Ссылка скопирована.";
    } catch {
      find("#desk-status").textContent = "Скопируйте выделенную ссылку вручную.";
    }
  });
}
