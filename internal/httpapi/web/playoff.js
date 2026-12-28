// Functions receive the current event snapshot. The server owns the draw and advancement.
function showResults(view) {
  const panel = find("#results");
  panel.hidden = !view.results;
  if (!view.results) return;
  const rows = document.createDocumentFragment();
  for (const result of view.results) {
    const row = element("tr", "");
    const label = ["", "Золото", "Серебро", "Бронза"][result.place];
    row.append(element("td", result.place), element("td", view.names[result.seed - 1]),
      element("td", label || ""));
    rows.append(row);
  }
  find("#places").replaceChildren(rows);
  find("#result-rule").hidden = !view.playoff;
}

function showSeeding(view) {
  let form = find("#seeding");
  form.hidden = !key || !view.qualified || Boolean(view.playoff) || view.finished !== view.total;
  if (form.hidden || form.dataset.ready === String(view.revision)) return;
  if (form.dataset.ready) {
    // Drop both the old order and the handler capturing it after a revised classification.
    const replacement = form.cloneNode(true);
    form.replaceWith(replacement);
    form = replacement;
    find("#decision").value = "";
  }
  const rows = view.standings;
  const order = rows.map(row => row.seed);
  const tie = rows.some((row, i) => i < view.qualified && row.place === rows[i + 1]?.place);
  find("#reason").hidden = !tie;
  find("#decision").required = tie;
  find("#decision").disabled = !tie;
  find("#selection").textContent = "В сетку выходят " + view.qualified +
    " из " + rows.length + ". " + (tie
      ? "Стрелками расставьте бойцов с одинаковым местом. Укажите решение главного судьи."
      : "Посев рассчитан по итогам пулов.");

  function redraw() {
    const list = document.createDocumentFragment();
    for (let i = 0; i < order.length; i++) {
      if (i >= view.qualified && rows[i].place > view.qualified) break;
      const item = element("li", "");
      item.append(element("span", (i < view.qualified ? (i + 1) + ". " : "Резерв · ") +
        view.names[order[i] - 1]));
      if (i >= view.qualified) item.className = "reserve";
      for (const step of [-1, 1]) {
        const to = i + step;
        if (rows[to]?.place !== rows[i].place) continue;
        const move = element("button", step < 0 ? "↑" : "↓");
        move.type = "button";
        move.setAttribute("aria-label", view.names[order[i] - 1] + (step < 0 ? " выше" : " ниже"));
        move.addEventListener("click", () => {
          [order[i], order[to]] = [order[to], order[i]];
          redraw();
        });
        item.append(move);
      }
      list.append(item);
    }
    find("#seed-order").replaceChildren(list);
  }
  redraw();
  form.dataset.ready = String(view.revision);
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (opening || current.playoff) return;
    if (!confirm("Утвердить посев и открыть плей-офф? Посев фиксируется при открытии первого протокола плей-офф.")) return;
    const button = find("#approve");
    opening = true;
    button.disabled = true;
    message("");
    try {
      const response = await fetch(url + "/playoff", {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: "Bearer " + key },
        body: JSON.stringify({ revision: view.revision, seeds: order.slice(0, view.qualified), decision: find("#decision").value.trim() }),
        signal: AbortSignal.timeout(10000),
      });
      if (!response.ok) {
        message((await response.json()).error);
        alertBox.scrollIntoView({ block: "nearest" });
        return;
      }
      history.replaceState(null, "", "#playoff");
      find("#public").hash = location.hash;
      opening = false;
      await refresh();
    } catch {
      message("Ответ не получен. Обновите расписание и проверьте, утверждён ли посев.");
      alertBox.scrollIntoView({ block: "nearest" });
    } finally {
      opening = false;
      button.disabled = false;
    }
  });
}

function showPlayoff(view) {
  const stage = view.playoff;
  find("#playoff").hidden = !stage;
  if (!stage) return;
  const name = seed => view.names[seed - 1];
  find("#playoff-status").textContent = "Завершено " + stage.finished + " из " + stage.matches.length;
  find("#byes").hidden = !stage.byes?.length;
  if (stage.byes?.length) {
    find("#byes").textContent = "Проход без первого боя · " + stage.byes.map(name).join(", ");
  }
  const decision = find("#approved-order");
  decision.textContent = stage.seeds.map((seed, index) => (index + 1) + ". " + name(seed)).join(" · ");
  if (stage.decision) decision.append(element("p", "Решение судьи · " + stage.decision));

  const groups = document.createDocumentFragment();
  let round = 0;
  let section;
  for (const match of stage.matches) {
    if (round !== match.round) {
      round = match.round;
      section = element("div", "");
      section.className = "stage";
      section.append(element("h3", round === 2 ? "За медали" : round === 4 ? "Полуфиналы" :
        round === 8 ? "Четвертьфиналы" : "1/" + (round / 2) + " финала"));
      groups.append(section);
    }
    const label = match.bronze ? "За бронзу" : round === 2 ? "Финал" : "Бой №" + match.number;
    section.append(element("h4", label), matchRow(match));
  }
  find("#bracket").replaceChildren(groups);
}
