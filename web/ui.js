import { preview } from "./transport.js";
export { api, preview } from "./transport.js";
export const $ = (s) => document.querySelector(s);
export const cats = {
  Semua: "all",
  Keramik: "ceramic",
  Anyaman: "weave",
  Tekstil: "textile",
  Aroma: "aroma",
  Kayu: "wood",
};
export const presets = {
  mug: "Cangkir",
  vas: "Vas",
  rotan: "Rotan",
  linen: "Linen",
  lilin: "Lilin",
  mangkuk: "Mangkuk",
};
export const money = (n) =>
  new Intl.NumberFormat("id-ID", {
    style: "currency",
    currency: "IDR",
    minimumFractionDigits: 0,
    maximumFractionDigits: 0,
  })
    .format(n)
    .replace(/\s/g, "");
export const h = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
export const ico = (name) =>
  `<svg aria-hidden="true" focusable="false"><use href="/assets/icons.svg#${h(name)}"></use></svg>`;
export const button = (act, label, id = "", kind = "soft") =>
  `<button type="button" class="btn ${kind}" data-action="${h(act)}" data-id="${h(id)}">${h(label)}</button>`;
export const imageURL = (p) =>
  p.image === "custom"
    ? preview && p.demo_photo
      ? p.demo_photo
      : `/api/photos/${Number(p.id)}?v=${Number(p.version)}`
    : `/assets/${presets[p.image] ? p.image : "mug"}.webp`;
export const empty = (icon, title, hint, action = "") =>
  `<div class="empty">${ico(icon)}<strong>${h(title)}</strong><p>${h(hint)}</p>${action}</div>`;
export function stored(key, fallback, store = localStorage) {
  try {
    return JSON.parse(store.getItem("temu." + key)) ?? fallback;
  } catch {
    return fallback;
  }
}
export function persist(key, value, store = localStorage) {
  try {
    store.setItem("temu." + key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}
let lastFocus = null,
  toastTimer;
export function modal(title, html, wide = false) {
  const d = $("#dialog");
  if (!d.open) lastFocus = document.activeElement;
  $("#dialog-title").textContent = title;
  $("#dialog-content").innerHTML =
    html + '<div id="modal-feedback" role="status"></div>';
  d.classList.toggle("wide", wide);
  if (!d.open) d.showModal();
  d.scrollTop = 0;
}
export function closeModal() {
  const d = $("#dialog");
  if (d.open) d.close();
}
$("#dialog").addEventListener("close", () => {
  if (lastFocus?.isConnected) lastFocus.focus({ preventScroll: true });
});
$("#dialog").addEventListener("click", (ev) => {
  if (ev.target === $("#dialog")) {
    const b = ev.target.getBoundingClientRect();
    if (
      ev.clientX < b.left ||
      ev.clientX > b.right ||
      ev.clientY < b.top ||
      ev.clientY > b.bottom
    )
      closeModal();
  }
});
export function message(msg, error = false) {
  if ($("#dialog").open) {
    const el = $("#modal-feedback");
    el.className = error ? "error" : "notice";
    el.textContent = msg;
    el.scrollIntoView({ block: "nearest" });
    return;
  }
  const el = $("#toast");
  el.textContent = msg;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.hidden = true), 3300);
}
export async function fileData(file) {
  if (!file || !file.size) return "";
  if (
    !["image/jpeg", "image/png"].includes(file.type) ||
    file.size > 2 * 1024 * 1024
  )
    throw new Error("Gunakan foto JPG/PNG maksimal 2 MB.");
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(r.result);
    r.onerror = () => reject(new Error("Foto tidak dapat dibaca."));
    r.readAsDataURL(file);
  });
}
export const state = {
  user: null,
  mode: "",
  products: [],
  mine: [],
  cart: stored("cart", {}),
  favorites: stored("favorites", []),
  category: "Semua",
  query: "",
  sort: "curated",
  favoriteView: false,
  afterLogin: "account",
  orderID: "",
};
if (!state.cart || typeof state.cart !== "object" || Array.isArray(state.cart))
  state.cart = {};
if (!Array.isArray(state.favorites)) state.favorites = [];
