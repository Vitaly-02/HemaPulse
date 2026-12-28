// Judge notes are read on demand with the organizer key, never via the public snapshot.
const editor = find("#correction");
const correctionForm = find("#correction-form");
const fields = correctionForm.elements;
const previewButton = find("#review-score");
const withdrawButton = find("#withdraw-draw");
let selectedMatch;
let checked;
let reviewedDraw;
let submitting = false;

function correctionStatus(text) {
  find("#edit-status").textContent = text;
}

function invalidateReview() {
  checked = null;
  reviewedDraw = null;
  find("#impact").replaceChildren();
  previewButton.textContent = "Проверить последствия";
  withdrawButton.hidden = true;
  correctionStatus("");
}

async function organizerRequest(path, body) {
  const response = await fetch(url + path, {
    method: body ? "POST" : "GET",
    headers: { Authorization: "Bearer " + key, "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
    signal: AbortSignal.timeout(12000),
  });
  const result = await response.json();
  if (!response.ok) throw new Error(result.error);
  return result;
}

function protocolPath() {
  return "/matches/" + selectedMatch.number + "/corrections";
}

async function editScore(match) {
  selectedMatch = match;
  correctionForm.reset();
  invalidateReview();
  fields.red.value = match.redScore;
  fields.blue.value = match.blueScore;
  find("#edit-red").textContent = current.names[match.red - 1];
  find("#edit-blue").textContent = current.names[match.blue - 1];
  find("#edit-title").textContent = "Бой №" + match.number + " · " + match.redScore + " : " + match.blueScore;
  const list = find("#changes");
  find("#journal").open = false;
  list.replaceChildren();
  find("#journal").hidden = !match.revisions;
  editor.showModal();
  if (!match.revisions) return;
  try {
    const { history } = await organizerRequest(protocolPath());
    if (match !== selectedMatch) return;
    for (const change of history || []) {
      const row = element("li", change.before.join(" : ") + " → " + change.after.join(" : "));
      row.append(element("small", new Date(change.at).toLocaleString("ru-RU") + " · " + change.official));
      row.append(element("div", change.reason));
      list.append(row);
    }
  } catch {
    if (match === selectedMatch) list.append(element("li", "Не удалось загрузить журнал. Откройте протокол повторно."));
  }
}

async function submitReview(withdraw) {
  if (submitting || !key || !selectedMatch) return;
  if (withdraw && (!reviewedDraw || !confirm("Отозвать посев? Перед плей-офф потребуется заново проверить и утвердить пары."))) return;
  submitting = true;
  find("#edit-fields").inert = true;
  find("#cancel-edit").disabled = true;
  previewButton.disabled = true;
  withdrawButton.disabled = true;
  correctionStatus("Проверяем протокол…");
  try {
    if (withdraw) {
      await organizerRequest("/playoff/withdraw", reviewedDraw);
      invalidateReview();
      correctionStatus("Посев отозван. Ещё раз проверьте последствия правки.");
      await refresh();
      return;
    }
    const input = {
      version: selectedMatch.version,
      red: fields.red.valueAsNumber, blue: fields.blue.valueAsNumber,
      official: fields.official.value.trim(), reason: fields.reason.value.trim(),
      confirm: checked || "",
    };
    const result = await organizerRequest(protocolPath(), input);
    if (result.saved) {
      editor.close();
      await refresh();
      return;
    }
    invalidateReview();
    find("#impact").replaceChildren(...result.changes.map(text => element("li", text)));
    if (result.blocked) {
      correctionStatus(result.blocked);
      const stage = current.playoff;
      if (result.withdraw && stage) {
        reviewedDraw = { seeds: stage.seeds, decision: stage.decision, revision: stage.revision };
        withdrawButton.hidden = false;
      }
    } else {
      checked = result.confirm;
      previewButton.textContent = "Подтвердить счёт " + input.red + " : " + input.blue;
      correctionStatus("Проверьте изменения перед подтверждением.");
    }
  } catch (error) {
    invalidateReview();
    correctionStatus(error.name === "Error" ? error.message :
      "Ответ не получен. Обновите расписание и проверьте журнал перед повтором.");
  } finally {
    submitting = false;
    find("#edit-fields").inert = false;
    find("#cancel-edit").disabled = false;
    previewButton.disabled = false;
    withdrawButton.disabled = false;
  }
}

correctionForm.addEventListener("input", invalidateReview);
correctionForm.addEventListener("submit", event => {
  event.preventDefault();
  submitReview(false);
});
withdrawButton.addEventListener("click", () => submitReview(true));
find("#cancel-edit").addEventListener("click", () => editor.close());
editor.addEventListener("cancel", event => { if (submitting) event.preventDefault(); });
editor.addEventListener("close", () => { selectedMatch = null; });
