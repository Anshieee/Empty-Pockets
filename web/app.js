"use strict";

// The page only sends files to the local server and shows its answer. The values come from the
// user's files, so this file uses textContent and never innerHTML.

const $ = (id) => document.getElementById(id);

// Keep the token in memory only, and take it out of the address bar and the history.
const token = new URLSearchParams(location.search).get("token") || "";
history.replaceState(null, "", "/");

function show(text) {
  $("message").textContent = text;
  $("message").hidden = !text;
}

function add(parent, tag, text, className) {
  const e = document.createElement(tag);
  e.textContent = text;
  if (className) e.className = className;
  parent.append(e);
  return e;
}

function call(path, params, body) {
  return fetch("/api/" + path + "?" + new URLSearchParams(params), {
    method: "POST",
    headers: { "X-Pockets-Token": token },
    body,
  });
}

async function inspect(file) {
  const card = document.createElement("article");
  $("files").prepend(card);
  add(card, "h2", file.name);
  const state = add(card, "p", "Reading...");
  try {
    const res = await call("show", { name: file.name }, file);
    if (!res.ok) throw new Error(await res.text());
    const report = await res.json();
    state.textContent = report.error || report.skipped ||
      (report.leaks ? "This file reveals:" : "Empty Pockets found no hidden data to remove.");
    const list = add(card, "ul", "");
    for (const f of report.findings) {
      const li = add(list, "li", "");
      const stays = f.action === "keep";
      add(li, "span", stays ? "stays" : f.risk, "risk " + (stays ? "keep" : f.risk));
      add(li, "span", f.text + (f.reason ? " " + f.reason : ""));
      if (f.value) add(li, "span", f.value, "value");
    }
    if (report.leaks && !report.error) offer(card, file, state, [["Save a clean copy", ""]]);
  } catch (err) {
    state.textContent = err.message;
  }
}

// offer shows one button for each choice. The choice is empty, "accept" or "reject".
function offer(card, file, state, choices) {
  const row = add(card, "div", "", "actions");
  for (const [label, changes] of choices) {
    add(row, "button", label).addEventListener("click", async () => {
      row.remove();
      state.textContent = "Cleaning...";
      try {
        const res = await call("empty", { name: file.name, changes }, file);
        if (res.status === 409) {
          state.textContent = "This document has tracked changes. What must the clean copy contain?";
          offer(card, file, state, [["Accept all changes", "accept"], ["Reject all changes", "reject"]]);
          return;
        }
        if (!res.ok) throw new Error(await res.text());
        const a = document.createElement("a");
        a.href = URL.createObjectURL(await res.blob());
        a.download = decodeURIComponent(res.headers.get("X-Pockets-Name"));
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 60000);
        state.textContent = "Your browser saved " + a.download + ". The original did not change.";
      } catch (err) {
        state.textContent = err.message;
        offer(card, file, state, choices);
      }
    });
  }
}

async function take(files) {
  show("");
  for (const f of files) await inspect(f); // one at a time, because files can be large
}

$("pick").addEventListener("change", async (e) => {
  const files = [...e.target.files];
  e.target.value = ""; // so that the same file can be chosen again
  await take(files);
});
$("drop").addEventListener("dragleave", () => $("drop").classList.remove("over"));
// The whole page takes the drop. Without this, a miss makes the browser open the file.
document.addEventListener("dragover", (e) => {
  e.preventDefault();
  $("drop").classList.add("over");
});
document.addEventListener("drop", (e) => {
  e.preventDefault();
  $("drop").classList.remove("over");
  take([...e.dataTransfer.files]);
});

$("quit").addEventListener("click", async () => {
  try {
    await call("quit", {});
    document.querySelector("main").replaceChildren();
    add(document.querySelector("main"), "p", "Empty Pockets has stopped. You can close this tab.");
    $("quit").hidden = true;
  } catch (err) {
    show(err.message);
  }
});
