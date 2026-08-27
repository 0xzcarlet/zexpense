const state = {
  token: sessionStorage.getItem("zexpense_token") || "",
  email: sessionStorage.getItem("zexpense_email") || "",
  authMode: "login",
  transactions: [],
  transactionPage: 1,
  categories: [],
  imports: [],
  importTimer: null
};

const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];
const authView = $("#auth-view");
const appView = $("#app-view");
const money = new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", minimumFractionDigits: 0, maximumFractionDigits: 2 });
const dateLabel = new Intl.DateTimeFormat("en", { day: "numeric", month: "short", year: "numeric" });
const pageTitles = { dashboard: "Overview", transactions: "Transactions", categories: "Categories", imports: "BCA imports" };
let toastTimer;

function escapeHTML(value = "") {
  return String(value).replace(/[&<>'"]/g, char => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", "'": "&#39;", '"': "&quot;" })[char]);
}

function formatMoney(value) {
  return money.format(Number(value || 0));
}

function formatDate(value) {
  return dateLabel.format(new Date(value));
}

function today() {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function currentMonth() {
  return today().slice(0, 7);
}

async function api(path, options = {}) {
  const headers = new Headers(options.headers || {});
  if (state.token) headers.set("Authorization", `Bearer ${state.token}`);
  const response = await fetch(path, { ...options, headers });
  if (response.status === 401 && !path.includes("/auth/")) {
    logout(false);
    throw new Error("Your session expired. Please sign in again.");
  }
  const text = await response.text();
  const payload = text ? JSON.parse(text) : null;
  if (!response.ok) throw new Error(payload?.error || `Request failed (${response.status})`);
  return payload;
}

function notify(message, error = false) {
  const toast = $("#toast");
  toast.textContent = message;
  toast.className = `toast show${error ? " error" : ""}`;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { toast.className = "toast"; }, 3200);
}

function setBusy(button, busy, label) {
  if (busy) button.dataset.idleLabel = button.textContent;
  button.disabled = busy;
  button.textContent = busy ? label : button.dataset.idleLabel;
}

function showAuth() {
  authView.hidden = false;
  appView.hidden = true;
}

async function showApp() {
  authView.hidden = true;
  appView.hidden = false;
  $("#month-filter").value = $("#month-filter").value || currentMonth();
  $("#user-initial").textContent = (state.email[0] || "Z").toUpperCase();
  await loadAll();
}

function logout(showMessage = true) {
  state.token = "";
  sessionStorage.removeItem("zexpense_token");
  sessionStorage.removeItem("zexpense_email");
  clearTimeout(state.importTimer);
  showAuth();
  if (showMessage) notify("Signed out successfully.");
}

function setView(view) {
  $$("[data-panel]").forEach(panel => { panel.hidden = panel.dataset.panel !== view; });
  $$(".nav-item").forEach(item => item.classList.toggle("active", item.dataset.view === view));
  $("#page-title").textContent = pageTitles[view];
  if (view === "imports") loadImports();
}

function categoryName(id) {
  return state.categories.find(category => category.id === id)?.name || "Uncategorized";
}

function renderTransactions() {
  const body = $("#transactions-body");
  const pageSize = 10;
  const pageCount = Math.max(1, Math.ceil(state.transactions.length / pageSize));
  state.transactionPage = Math.min(state.transactionPage, pageCount);
  const start = (state.transactionPage - 1) * pageSize;
  // ponytail: client-side paging is enough for a personal ledger; use API cursors when payload size becomes measurable.
  const visibleTransactions = state.transactions.slice(start, start + pageSize);
  $("#transactions-empty").hidden = state.transactions.length > 0;
  body.innerHTML = visibleTransactions.map(transaction => {
    const sign = transaction.kind === "income" ? "+" : "−";
    return `<tr>
      <td><strong>${escapeHTML(transaction.description || "Untitled transaction")}</strong></td>
      <td>${escapeHTML(formatDate(transaction.occurred_at))}</td>
      <td>${escapeHTML(categoryName(transaction.category_id))}</td>
      <td><span class="source-pill">${escapeHTML(transaction.source)}</span></td>
      <td class="amount-column transaction-amount ${transaction.kind}">${sign}${escapeHTML(formatMoney(transaction.amount))}</td>
      <td><div class="table-actions"><button class="mini-button" type="button" data-edit-transaction="${transaction.id}">Edit</button><button class="mini-button danger" type="button" data-delete-transaction="${transaction.id}">Delete</button></div></td>
    </tr>`;
  }).join("");
  $("#transactions-pagination").hidden = state.transactions.length <= pageSize;
  $("#pagination-info").textContent = `${start + 1}–${Math.min(start + pageSize, state.transactions.length)} of ${state.transactions.length}`;
  $("#previous-page").disabled = state.transactionPage === 1;
  $("#next-page").disabled = state.transactionPage === pageCount;
  renderRecent();
  renderEntryNotes();
}

function renderRecent() {
  const container = $("#recent-transactions");
  const recent = state.transactions.slice(0, 5);
  if (!recent.length) {
    container.className = "transaction-list empty-state";
    container.textContent = "No transactions yet.";
    return;
  }
  container.className = "transaction-list";
  container.innerHTML = recent.map(transaction => {
    const sign = transaction.kind === "income" ? "+" : "−";
    return `<div class="transaction-row">
      <span class="transaction-glyph">${transaction.kind === "income" ? "↙" : "↗"}</span>
      <span class="transaction-copy"><strong>${escapeHTML(transaction.description || "Untitled transaction")}</strong><small>${escapeHTML(categoryName(transaction.category_id))} · ${escapeHTML(formatDate(transaction.occurred_at))}</small></span>
      <span class="transaction-amount ${transaction.kind}">${sign}${escapeHTML(formatMoney(transaction.amount))}</span>
    </div>`;
  }).join("");
}

function renderEntryNotes() {
  const month = $("#month-filter").value;
  const monthly = state.transactions.filter(item => item.occurred_at.slice(0, 7) === month);
  const income = monthly.filter(item => item.kind === "income").length;
  const expense = monthly.filter(item => item.kind === "expense").length;
  $("#income-note").textContent = `${income} ${income === 1 ? "entry" : "entries"} this month`;
  $("#expense-note").textContent = `${expense} ${expense === 1 ? "entry" : "entries"} this month`;
}

function renderCategories() {
  const grid = $("#category-grid");
  if (!state.categories.length) {
    grid.innerHTML = '<div class="empty-state">No categories yet.</div>';
    return;
  }
  grid.innerHTML = state.categories.map(category => `<article class="category-card">
    <span class="category-glyph">${escapeHTML(category.name.slice(0, 1).toUpperCase())}</span>
    <span><h3>${escapeHTML(category.name)}</h3><p>${escapeHTML(category.kind)}</p></span>
    <span class="category-actions"><button class="mini-button" type="button" data-edit-category="${category.id}">Edit</button><button class="mini-button danger" type="button" data-delete-category="${category.id}">×</button></span>
  </article>`).join("");
  refreshCategorySelect();
}

function renderImports() {
  const container = $("#import-list");
  if (!state.imports.length) {
    container.className = "import-list empty-state";
    container.textContent = "No statement imports yet.";
    return;
  }
  container.className = "import-list";
  container.innerHTML = state.imports.map(item => `<div class="import-item">
    <span class="transaction-glyph">PDF</span>
    <span class="import-copy"><strong>${escapeHTML(item.filename)}</strong><small>${escapeHTML(formatDate(item.created_at))}${item.error ? ` · ${escapeHTML(item.error)}` : ""}</small></span>
    <span class="status-pill ${escapeHTML(item.status)}">${escapeHTML(item.status)}</span>
  </div>`).join("");
  clearTimeout(state.importTimer);
  if (state.imports.some(item => item.status === "queued")) state.importTimer = setTimeout(loadImports, 2500);
}

async function loadTransactions() {
  state.transactions = await api("/api/transactions");
  renderTransactions();
}

async function loadCategories() {
  state.categories = await api("/api/categories");
  renderCategories();
}

async function loadImports() {
  try {
    const completed = new Set(state.imports.filter(item => item.status === "completed").map(item => item.id));
    state.imports = await api("/api/imports");
    const newlyCompleted = state.imports.some(item => item.status === "completed" && !completed.has(item.id));
    renderImports();
    if (newlyCompleted) await Promise.all([loadTransactions(), loadReport()]);
  } catch (error) { notify(error.message, true); }
}

async function loadReport() {
  const month = $("#month-filter").value || currentMonth();
  const report = await api(`/api/reports/monthly?month=${encodeURIComponent(month)}`);
  $("#income-value").textContent = formatMoney(report.income);
  $("#expense-value").textContent = formatMoney(report.expense);
  $("#balance-value").textContent = formatMoney(report.balance);
  renderEntryNotes();
}

async function loadAll() {
  try {
    await Promise.all([loadCategories(), loadTransactions(), loadImports(), loadReport()]);
  } catch (error) { notify(error.message, true); }
}

function refreshCategorySelect(selected = "") {
  const select = $("#transaction-category");
  const kind = $("#transaction-kind").value;
  select.innerHTML = '<option value="">Uncategorized</option>' + state.categories
    .filter(category => category.kind === kind)
    .map(category => `<option value="${category.id}">${escapeHTML(category.name)}</option>`).join("");
  select.value = selected;
}

function openTransaction(transaction = null) {
  $("#transaction-form").reset();
  $("#transaction-id").value = transaction?.id || "";
  $("#transaction-dialog-title").textContent = transaction ? "Edit transaction" : "Add transaction";
  $("#transaction-kind").value = transaction?.kind || "expense";
  $("#transaction-date").value = transaction?.occurred_at?.slice(0, 10) || today();
  $("#transaction-amount").value = transaction?.amount || "";
  $("#transaction-description").value = transaction?.description || "";
  refreshCategorySelect(transaction?.category_id || "");
  $("#transaction-dialog").showModal();
}

function openCategory(category = null) {
  $("#category-form").reset();
  $("#category-id").value = category?.id || "";
  $("#category-dialog-title").textContent = category ? "Edit category" : "Add category";
  $("#category-name").value = category?.name || "";
  $("#category-kind").value = category?.kind || "expense";
  $("#category-dialog").showModal();
}

$$('[data-auth-mode]').forEach(button => button.addEventListener("click", () => {
  state.authMode = button.dataset.authMode;
  $$("[data-auth-mode]").forEach(tab => {
    const active = tab === button;
    tab.classList.toggle("active", active);
    tab.setAttribute("aria-selected", String(active));
  });
  const registering = state.authMode === "register";
  $("#auth-title").textContent = registering ? "Create your account" : "Sign in to your account";
  $("#auth-subtitle").textContent = registering ? "A private workspace for everyday money." : "Your finances are waiting, right where you left them.";
  $("#auth-submit").textContent = registering ? "Create account" : "Sign in";
  $("#auth-password").autocomplete = registering ? "new-password" : "current-password";
  $("#auth-error").textContent = "";
}));

$("#auth-form").addEventListener("submit", async event => {
  event.preventDefault();
  const button = $("#auth-submit");
  const email = $("#auth-email").value.trim().toLowerCase();
  setBusy(button, true, state.authMode === "register" ? "Creating account…" : "Signing in…");
  $("#auth-error").textContent = "";
  try {
    const result = await api(`/api/auth/${state.authMode}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email, password: $("#auth-password").value })
    });
    state.token = result.access_token;
    state.email = email;
    sessionStorage.setItem("zexpense_token", state.token);
    sessionStorage.setItem("zexpense_email", email);
    await showApp();
  } catch (error) { $("#auth-error").textContent = error.message; }
  finally { setBusy(button, false); }
});

$$('[data-view]').forEach(button => button.addEventListener("click", () => setView(button.dataset.view)));
$("#logout-button").addEventListener("click", () => confirm("Sign out of Zexpense?") && logout());
$("#month-filter").addEventListener("change", () => loadReport().catch(error => notify(error.message, true)));
$$('[data-open-transaction]').forEach(button => button.addEventListener("click", () => openTransaction()));
$("#add-category-button").addEventListener("click", () => openCategory());
$("#refresh-imports-button").addEventListener("click", loadImports);
$("#previous-page").addEventListener("click", () => { state.transactionPage--; renderTransactions(); });
$("#next-page").addEventListener("click", () => { state.transactionPage++; renderTransactions(); });
$("#transaction-kind").addEventListener("change", () => refreshCategorySelect());
$$('[data-close-dialog]').forEach(button => button.addEventListener("click", () => button.closest("dialog").close()));

$("#transaction-form").addEventListener("submit", async event => {
  event.preventDefault();
  const id = $("#transaction-id").value;
  const submit = event.submitter;
  setBusy(submit, true, "Saving…");
  try {
    await api(`/api/transactions${id ? `/${id}` : ""}`, {
      method: id ? "PUT" : "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        date: $("#transaction-date").value,
        kind: $("#transaction-kind").value,
        amount: $("#transaction-amount").value,
        description: $("#transaction-description").value.trim(),
        category_id: $("#transaction-category").value
      })
    });
    $("#transaction-dialog").close();
    if (!id) state.transactionPage = 1;
    await loadTransactions();
    setTimeout(() => loadReport().catch(() => {}), 350);
    notify(id ? "Transaction updated." : "Transaction added.");
  } catch (error) { notify(error.message, true); }
  finally { setBusy(submit, false); }
});

$("#transactions-body").addEventListener("click", async event => {
  const edit = event.target.closest("[data-edit-transaction]");
  const remove = event.target.closest("[data-delete-transaction]");
  if (edit) openTransaction(state.transactions.find(item => item.id === edit.dataset.editTransaction));
  if (remove && confirm("Delete this transaction?")) {
    try {
      await api(`/api/transactions/${remove.dataset.deleteTransaction}`, { method: "DELETE" });
      await loadTransactions();
      setTimeout(() => loadReport().catch(() => {}), 350);
      notify("Transaction deleted.");
    } catch (error) { notify(error.message, true); }
  }
});

$("#category-form").addEventListener("submit", async event => {
  event.preventDefault();
  const id = $("#category-id").value;
  const submit = event.submitter;
  setBusy(submit, true, "Saving…");
  try {
    await api(`/api/categories${id ? `/${id}` : ""}`, {
      method: id ? "PUT" : "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: $("#category-name").value.trim(), kind: $("#category-kind").value })
    });
    $("#category-dialog").close();
    await loadCategories();
    renderTransactions();
    notify(id ? "Category updated." : "Category added.");
  } catch (error) { notify(error.message, true); }
  finally { setBusy(submit, false); }
});

$("#category-grid").addEventListener("click", async event => {
  const edit = event.target.closest("[data-edit-category]");
  const remove = event.target.closest("[data-delete-category]");
  if (edit) openCategory(state.categories.find(item => item.id === edit.dataset.editCategory));
  if (remove && confirm("Delete this category? Existing transactions will become uncategorized in the UI.")) {
    try {
      await api(`/api/categories/${remove.dataset.deleteCategory}`, { method: "DELETE" });
      await loadCategories();
      renderTransactions();
      notify("Category deleted.");
    } catch (error) { notify(error.message, true); }
  }
});

$("#statement-file").addEventListener("change", event => {
  $("#file-name").textContent = event.target.files[0]?.name || "PDF up to 20 MB";
});

$("#import-form").addEventListener("submit", async event => {
  event.preventDefault();
  const submit = event.submitter;
  const file = $("#statement-file").files[0];
  if (!file) return;
  const form = new FormData();
  form.append("statement", file);
  setBusy(submit, true, "Uploading…");
  try {
    await api("/api/imports", { method: "POST", body: form });
    event.target.reset();
    $("#file-name").textContent = "PDF up to 20 MB";
    await loadImports();
    notify("Statement queued for import.");
  } catch (error) { notify(error.message, true); }
  finally { setBusy(submit, false); }
});

if (state.token) showApp(); else showAuth();
