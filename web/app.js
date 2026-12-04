import {
  $,
  api,
  button,
  cats,
  closeModal,
  empty,
  h,
  ico,
  imageURL,
  message,
  modal,
  money,
  persist,
  preview,
  state,
} from "./ui.js";
import {
  deleteConfirm,
  productForm,
  removeProduct,
  saveProduct,
  shop,
} from "./shop.js";
import {
  addCart,
  cart,
  changeQty,
  checkoutForm,
  orders,
  pay,
  resolveDemo,
  saveCart,
  submitCheckout,
} from "./orders.js";

function render() {
  const grid = $("#products");
  grid.setAttribute("aria-busy", "false");
  $("#catalog-error").textContent = "";
  $("#filters").innerHTML = Object.entries(cats)
    .map(
      ([c, icon]) =>
        `<button type="button" class="chip ${state.category === c ? "selected" : ""}" data-action="filter" data-id="${h(c)}" aria-pressed="${state.category === c}">${ico(icon)}${h(c)}</button>`,
    )
    .join("");
  const q = state.query.trim().toLocaleLowerCase("id");
  $(".hero").hidden = Boolean(q) || state.favoriteView;
  let rows = state.products.filter(
    (p) =>
      (state.category === "Semua" || p.category === state.category) &&
      (!state.favoriteView || state.favorites.includes(p.id)) &&
      (!q ||
        (p.name + " " + p.seller + " " + p.category)
          .toLocaleLowerCase("id")
          .includes(q)),
  );
  const cmp = {
    low: (a, b) => a.price - b.price,
    high: (a, b) => b.price - a.price,
    new: (a, b) => b.id - a.id,
    name: (a, b) => a.name.localeCompare(b.name, "id"),
  };
  if (cmp[state.sort]) rows.sort(cmp[state.sort]);
  $("#catalog-title").textContent = state.favoriteView
    ? "Karya favorit"
    : "Jelajahi karya";
  $("#result-count").textContent = rows.length + " karya";
  $('[data-action="favorites"]').setAttribute(
    "aria-pressed",
    String(state.favoriteView),
  );
  grid.innerHTML = rows.length
    ? rows.map((p) => card(p)).join("")
    : empty(
        state.favoriteView ? "heart" : "search",
        state.favoriteView
          ? "Belum ada karya yang cocok"
          : "Karya tidak ditemukan",
        state.favoriteView
          ? "Simpan karya lewat ikon hati atau ubah filter Anda."
          : "Coba kata kunci atau kategori lain.",
        button("catalog", "Lihat semua karya"),
      );
  saveCart();
}
function card(p) {
  const fav = state.favorites.includes(p.id);
  return `<article class="card"><div class="card-photo"><button class="photo-btn" data-action="detail" data-id="${p.id}" aria-label="Lihat ${h(p.name)}"><img src="${h(imageURL(p))}" alt="${h(p.name)}" loading="lazy" width="506" height="506"></button><button class="fav" aria-label="${fav ? "Hapus" : "Simpan"} ${h(p.name)} ${fav ? "dari" : "ke"} favorit" aria-pressed="${fav}" data-action="heart" data-id="${p.id}">${ico("heart")}</button></div><div class="card-meta">${h(p.category)}</div><button class="product-name" data-action="detail" data-id="${p.id}">${h(p.name)}</button><p class="card-by">${h(p.seller)}</p><div class="card-bottom"><span class="price">${money(p.price)}</span>${p.stock > 0 ? `<button class="add-btn" data-action="add" data-id="${p.id}" aria-label="Tambahkan ${h(p.name)} ke keranjang">${ico("plus")}</button>` : '<span class="muted">Habis</span>'}</div></article>`;
}
async function reload() {
  state.products = await api("products");
  render();
}
function selectCatalog(category = "Semua", favorites = false) {
  closeModal();
  state.category = category;
  state.favoriteView = favorites;
  state.query = "";
  $("#search").value = "";
  render();
  $("#katalog").scrollIntoView({ block: "start" });
}
function detail(id) {
  const p = state.products.find((x) => x.id === Number(id));
  if (!p) throw new Error("Produk tidak ditemukan.");
  modal(
    p.name,
    `<div class="detail-grid"><img src="${h(imageURL(p))}" alt="${h(p.name)}"><div><p class="card-meta">${h(p.category)}</p><p class="muted">Oleh ${h(p.seller)}</p><p class="price detail-price">${money(p.price)}</p><p class="desc">${h(p.description)}</p><p class="muted">Stok tersedia · ${p.stock}</p><button class="btn dark" data-action="add" data-id="${p.id}" ${p.stock < 1 ? "disabled" : ""}>${ico("bag")} Tambah ke keranjang</button><div>${button("cart", "Lihat keranjang", "", "text-btn")}</div></div></div>`,
    true,
  );
}
function auth(kind = "login", next = "account") {
  state.afterLogin = next;
  const register = kind === "register";
  if (preview) {
    modal(
      "Coba akun demo",
      `<div class="stack"><div class="notice">Pratinjau ini memakai akun contoh. Produk, pesanan, dan hasil simulasi disimpan di browser ini.</div>${button("demo-login", "Gunakan akun demo", "", "dark")}</div>`,
    );
    return;
  }
  modal(
    register ? "Buat akun" : "Masuk",
    `<form id="auth-form" data-kind="${kind}" class="stack">${register ? '<label class="field">Nama atau nama toko<input autocomplete="name" name="name" minlength="2" maxlength="65" required></label>' : ""}<label class="field">Email<input type="email" name="email" autocomplete="email" maxlength="254" required></label><label class="field">Kata sandi<input type="password" name="password" autocomplete="${register ? "new-password" : "current-password"}" minlength="${register ? 10 : 1}" maxlength="128" required>${register ? '<small class="muted">Minimal 10 karakter.</small>' : ""}</label><button class="btn dark" type="submit">${register ? "Buat akun" : "Masuk"}</button><button type="button" class="text-btn" data-action="${register ? "login" : "register"}">${register ? "Sudah punya akun? Masuk" : "Belum punya akun? Daftar"}</button></form>`,
  );
}
function account() {
  if (!state.user) return auth();
  modal(
    "Akun saya",
    `<p><strong>${h(state.user.name)}</strong><br><span class="muted">${h(state.user.email)}</span></p><div class="account-menu">${button("orders", "Pesanan saya")}${button("shop", "Toko saya")}${button("favorites", "Karya favorit")}${button("logout", "Keluar", "", "soft")}</div>`,
  );
}
function authLabel() {
  const el = $("#account-label");
  el.textContent = state.user ? state.user.name.split(" ")[0] : "Masuk";
  $('[data-action="account"]').title = state.user
    ? "Akun " + state.user.name
    : "Masuk";
}
async function gated(next, fn) {
  if (!state.user) {
    auth("login", next);
    return;
  }
  await fn();
}
async function afterLogin() {
  authLabel();
  const next = state.afterLogin;
  state.afterLogin = "account";
  if (next === "checkout") return checkoutForm();
  if (next === "shop") return shop();
  if (next === "orders") return orders();
  return account();
}
const actions = {
  close: () => closeModal(),
  top: () => window.scrollTo({ top: 0, behavior: "smooth" }),
  catalog: () => selectCatalog(),
  "hero-collection": () => selectCatalog("Keramik"),
  filter: (id) => {
    state.category = id;
    render();
  },
  favorites: () => selectCatalog("Semua", !state.favoriteView),
  heart: (id) => {
    id = Number(id);
    state.favorites = state.favorites.includes(id)
      ? state.favorites.filter((x) => x !== id)
      : [...state.favorites, id];
    persist("favorites", state.favorites);
    render();
    const btn = document.querySelector(
      '[data-action=heart][data-id="' + id + '"]',
    );
    btn?.focus({ preventScroll: true });
  },
  detail,
  add: (id) => addCart(Number(id)),
  cart,
  minus: (id) => changeQty(id, -1),
  plus: (id) => changeQty(id, 1),
  "remove-line": (id) => {
    delete state.cart[id];
    saveCart();
    cart();
  },
  checkout: () => gated("checkout", checkoutForm),
  account,
  register: () => auth("register", state.afterLogin),
  login: () => auth("login", state.afterLogin),
  "demo-login": async () => {
    state.user = await api("login", "POST", {});
    await afterLogin();
  },
  logout: async () => {
    await api("logout", "POST", {});
    state.user = null;
    state.mine = [];
    state.afterLogin = "account";
    authLabel();
    closeModal();
    message("Anda telah keluar.");
  },
  shop: () => gated("shop", shop),
  sales: () => gated("shop", () => shop("sales")),
  "new-product": () => productForm(),
  "edit-product": productForm,
  "delete-confirm": deleteConfirm,
  "delete-product": (id) => removeProduct(id, reload),
  orders: () => gated("orders", orders),
  pay,
  "demo-paid": (id) => resolveDemo(id, "paid", reload),
  "demo-cancel": (id) => resolveDemo(id, "cancelled", reload),
  "refresh-order": async (id) => {
    await api("orders/" + id + "/refresh", "POST", {});
    await reload();
    await orders();
    message("Status pesanan diperbarui.");
  },
  retry: () => boot(),
};
document.addEventListener("click", async (e) => {
  const b = e.target.closest("button[data-action]");
  if (!b || b.disabled || !actions[b.dataset.action]) return;
  const name = b.dataset.action;
  const lock = [
    "demo-login",
    "logout",
    "delete-product",
    "pay",
    "demo-paid",
    "demo-cancel",
    "refresh-order",
  ].includes(name);
  if (lock) b.disabled = true;
  try {
    await actions[name](b.dataset.id);
  } catch (err) {
    message(err.message, true);
  } finally {
    if (lock) b.disabled = false;
  }
});
document.addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target,
    b = f.querySelector("[type=submit]");
  if (!b || b.disabled) return;
  b.disabled = true;
  try {
    if (f.id === "auth-form") {
      const d = new FormData(f),
        v = { email: d.get("email"), password: d.get("password") };
      if (f.dataset.kind === "register") v.name = d.get("name");
      state.user = await api(f.dataset.kind, "POST", v);
      await afterLogin();
    } else if (f.id === "product-form") await saveProduct(f, reload);
    else if (f.id === "checkout-form") await submitCheckout(f, reload);
  } catch (err) {
    message(err.message, true);
  } finally {
    b.disabled = false;
  }
});
$("#search").addEventListener("input", (e) => {
  state.query = e.target.value;
  render();
});
$("#sort").addEventListener("change", (e) => {
  state.sort = e.target.value;
  render();
});
async function boot() {
  try {
    const [session, products] = await Promise.all([
      api("session"),
      api("products"),
    ]);
    state.user = session.user;
    state.mode = session.mode;
    state.products = products;
    authLabel();
    render();
    $("#preview-note").hidden = !preview;
    if (new URLSearchParams(location.search).has("pesanan")) {
      history.replaceState(null, "", location.pathname);
      await gated("orders", orders);
    }
  } catch (err) {
    $("#products").setAttribute("aria-busy", "false");
    $("#catalog-error").innerHTML =
      `<div class="error">${h(err.message)} ${button("retry", "Coba lagi")}</div>`;
  }
}
boot();
