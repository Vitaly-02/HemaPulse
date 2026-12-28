const field = document.querySelector("#source");
const form = document.querySelector("form");
const panel = document.querySelector("#list");
const statusBox = document.querySelector("[role=alert]");
let revision = 0;

function eventCode(text) {
  const valid = /^[0-9a-f]{32}$/;
  if (valid.test(text)) return text;
  const url = new URL(text, location.href);
  const code = url.searchParams.get("event") || url.searchParams.get("id");
  if (!valid.test(code)) throw new Error("Проверьте ссылку на расписание или код турнира.");
  return code;
}

async function loadScreens() {
  const request = ++revision;
  panel.hidden = true;
  statusBox.hidden = true;
  try {
    const id = eventCode(field.value.trim());
    const response = await fetch("/api/v1/events/" + id, { signal: AbortSignal.timeout(10000) });
    const data = await response.json();
    if (request !== revision) return;
    if (!response.ok) throw new Error(data.error);
    document.querySelector("h2").textContent = data.title;
    const items = document.createDocumentFragment();
    for (const ring of data.rings) {
      const link = document.createElement("a");
      link.href = "/web/bout.html?event=" + id + "&ring=" + ring.number;
      link.textContent = "Ристалище №" + ring.number + " ↗";
      link.target = "_blank";
      link.rel = "noopener";
      items.append(link);
    }
    document.querySelector("#displays").replaceChildren(items);
    panel.hidden = false;
  } catch (error) {
    if (request !== revision) return;
    statusBox.textContent = error.name === "Error" ? error.message : "Проверьте ссылку и подключение к серверу.";
    statusBox.hidden = false;
  }
}

form.addEventListener("submit", event => {
  event.preventDefault();
  loadScreens();
});
field.addEventListener("input", () => { revision++; panel.hidden = true; statusBox.hidden = true; });
let recent = new URLSearchParams(location.search).get("event");
try {
  recent ||= localStorage.getItem("hemapulse.latest");
} catch {
  // A spectator can always paste a link without using local storage.
}
if (recent) {
  field.value = recent;
  loadScreens();
}
