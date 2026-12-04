import {
  $,
  api,
  button,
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
  stored,
} from "./ui.js";
const labels = {
  pending: "Menunggu pembayaran",
  paid: "Lunas",
  cancelled: "Dibatalkan",
  expired: "Kedaluwarsa",
  refunded: "Dana dikembalikan",
  partial_refund: "Pengembalian sebagian",
  review: "Pembayaran diterima · perlu tinjauan stok",
};
const shortDate = (t) =>
  new Intl.DateTimeFormat("id-ID", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: "Asia/Jakarta",
  }).format(new Date(t)) + " WIB";
export function cartRows() {
  return Object.entries(state.cart)
    .map(([id, qty]) => ({
      p: state.products.find((x) => x.id === Number(id)),
      id: Number(id),
      qty: Number(qty),
    }))
    .filter((x) => Number.isSafeInteger(x.qty) && x.qty > 0);
}
export function saveCart() {
  persist("cart", state.cart);
  const el = $("#cart-count"),
    n = cartRows().reduce((a, x) => a + x.qty, 0);
  el.textContent = n > 99 ? "99+" : String(n);
  el.hidden = !n;
}
export function addCart(id, qty = 1) {
  const p = state.products.find((x) => x.id === Number(id));
  if (!p) throw new Error("Produk sudah tidak tersedia.");
  const newQty = (Number(state.cart[id]) || 0) + qty;
  if (newQty > Math.min(99, p.stock))
    throw new Error("Jumlah melebihi stok yang tersedia.");
  state.cart[id] = newQty;
  saveCart();
  message(p.name + " ditambahkan ke keranjang.");
}
export function changeQty(id, delta) {
  const p = state.products.find((x) => x.id === Number(id));
  const next = Number(state.cart[id] || 0) + delta;
  if (next <= 0 || !p) delete state.cart[id];
  else {
    if (delta > 0 && next > Math.min(99, p.stock))
      throw new Error("Jumlah melebihi stok.");
    state.cart[id] = next;
  }
  saveCart();
  cart();
}
export function cart() {
  const lines = cartRows();
  if (!lines.length) {
    modal(
      "Keranjang",
      empty(
        "bag",
        "Keranjang Anda masih kosong",
        "Pilih karya dari katalog untuk mulai berbelanja.",
        button("catalog", "Jelajahi karya"),
      ),
    );
    return;
  }
  let total = 0,
    invalid = false;
  const body = lines
    .map(({ id, p, qty }) => {
      if (!p) {
        invalid = true;
        return `<div class="panel spread">Produk sudah tidak tersedia.${button("remove-line", "Hapus", id)}</div>`;
      }
      const low = qty > p.stock;
      if (low) invalid = true;
      total += p.price * qty;
      return `<div class="line-item"><img src="${h(imageURL(p))}" alt=""><div><strong>${h(p.name)}</strong><p class="muted">${money(p.price)} · ${h(p.seller)}</p>${low ? '<span class="warn-tone">Stok tersisa ' + p.stock + "</span>" : ""}<div class="stepper"><button data-action="minus" data-id="${id}" aria-label="Kurangi ${h(p.name)}">${ico("minus")}</button><span>${qty}</span><button data-action="plus" data-id="${id}" aria-label="Tambah ${h(p.name)}">${ico("plus")}</button></div></div><button class="icon-btn" data-action="remove-line" data-id="${id}" aria-label="Hapus ${h(p.name)} dari keranjang">${ico("trash")}</button></div>`;
    })
    .join("");
  modal(
    "Keranjang",
    body +
      `<div class="spread totals"><strong>Total</strong><strong class="price">${money(total)}</strong></div><p class="muted">Harga sudah termasuk pengiriman dalam negeri.</p><button class="btn dark full" data-action="checkout" ${invalid ? "disabled" : ""}>Lanjut checkout</button>`,
  );
}
export function checkoutForm() {
  const lines = cartRows();
  if (!lines.length || lines.some((x) => !x.p || x.qty > x.p.stock))
    return cart();
  const sum = lines.reduce((v, x) => v + x.p.price * x.qty, 0);
  modal(
    "Checkout",
    `<form id="checkout-form" class="stack">${preview ? '<div class="notice">Gunakan alamat contoh untuk mencoba alur belanja.</div>' : ""}<label class="field">Nama penerima<input name="recipient" autocomplete="name" minlength="2" maxlength="80" required value="${h(state.user.name)}"></label><label class="field">Nomor telepon<input name="phone" type="tel" autocomplete="tel" minlength="8" maxlength="23" placeholder="08…" required value="${preview ? "081200000000" : ""}"></label><label class="field">Alamat pengiriman<textarea name="address" autocomplete="street-address" minlength="10" maxlength="600" rows="3" placeholder="Jalan, nomor rumah, kecamatan, kota, kode pos" required>${preview ? "Jl. Contoh No. 1, Yogyakarta 55111" : ""}</textarea></label><div class="panel"><div class="spread"><span>Pengiriman domestik</span><span>Termasuk</span></div><hr class="divider"><div class="spread"><strong>Total pesanan</strong><strong>${money(sum)}</strong></div></div><p class="muted">${state.mode === "demo" ? "Simulasi pembayaran. Tidak ada uang yang ditagih." : state.mode === "sandbox" ? "Sandbox Midtrans aktif. Gunakan metode pembayaran uji." : "Pembayaran diproses di halaman resmi Midtrans."}</p><div class="row">${button("cart", "Kembali")}<button type="submit" class="btn dark grow">Buat pesanan</button></div></form>`,
  );
}
export function orderList(rows, seller = false) {
  return rows
    .map(
      (o) =>
        `<article class="panel"><div class="spread"><strong>${h(shortDate(o.created))}</strong><span class="status ${h(o.status)}">${h(labels[o.status] ?? o.status)}</span></div><p class="muted">${h(o.id)}${o.mode === "demo" ? " · Simulasi" : o.mode === "sandbox" ? " · Sandbox" : ""}</p><ul>${o.items.map((i) => `<li>${h(i.name)} × ${i.qty} · ${money(i.price * i.qty)}</li>`).join("")}</ul><div class="spread"><strong>${seller ? "Subtotal toko" : "Total"}</strong><strong>${money(o.total)}</strong></div>${o.address ? `<p class="muted">${h(o.recipient)} · ${h(o.phone)}<br>${h(o.address)}</p>` : ""}${!seller && o.status === "pending" ? `<p class="muted">Bayar sebelum ${h(shortDate(o.expires))}.</p><div class="row">${button("pay", "Lanjut bayar", o.id, "dark")}${button("refresh-order", "Periksa status", o.id)}</div>` : ""}</article>`,
    )
    .join("");
}
export async function orders() {
  const list = await api("orders");
  modal(
    "Pesanan saya",
    list.length
      ? '<div class="stack">' + orderList(list) + "</div>"
      : empty(
          "receipt",
          "Belum ada pesanan",
          "Pesanan dan status pembayaran Anda akan tampil di sini.",
          button("catalog", "Jelajahi karya"),
        ),
    true,
  );
}
export async function submitCheckout(form, reload) {
  const d = new FormData(form),
    data = {
      recipient: d.get("recipient").trim(),
      phone: d.get("phone").trim(),
      address: d.get("address").trim(),
      items: cartRows().map((x) => ({
        id: x.id,
        qty: x.qty,
        expected_price: x.p.price,
      })),
    };
  const bytes = new TextEncoder().encode(JSON.stringify([state.user.id, data]));
  const digest = Array.from(
    new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)),
    (v) => v.toString(16).padStart(2, "0"),
  ).join("");
  const draft = stored("checkout", {}, sessionStorage);
  const key = draft.digest === digest ? draft.key : crypto.randomUUID();
  persist("checkout", { digest, key }, sessionStorage);
  let out;
  try {
    out = await api("orders", "POST", { ...data, key });
  } catch (e) {
    if (e.status === 409) {
      await reload();
      cart();
    }
    throw e;
  }
  state.cart = {};
  saveCart();
  persist("checkout", {}, sessionStorage);
  await reload();
  await orders();
  try {
    await pay(out.id);
  } catch (e) {
    message("Pesanan tersimpan. " + e.message, true);
  }
}
export async function pay(id) {
  const out = await api("orders/" + id + "/pay", "POST", {});
  if (out.mode === "demo") {
    modal(
      "Simulasi pembayaran",
      `<div class="stack"><div class="notice">Mode demo lokal. Pilih hasil pembayaran untuk pesanan ini. Tidak ada uang yang ditagih.</div><p class="muted">${h(id)}</p><div class="row">${button("demo-paid", "Simulasikan lunas", id, "dark")}${button("demo-cancel", "Batalkan simulasi", id)}</div>${button("orders", "Pesanan saya")}</div>`,
    );
    return;
  }
  window.location.assign(out.url);
}
export async function resolveDemo(id, result, reload) {
  await api("orders/" + id + "/demo", "POST", { result });
  await reload();
  await orders();
}
