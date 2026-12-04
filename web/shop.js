import {
  $,
  api,
  button,
  cats,
  empty,
  fileData,
  h,
  ico,
  imageURL,
  message,
  modal,
  money,
  presets,
  state,
} from "./ui.js";
export async function shop(tab = "products") {
  let content;
  if (tab === "sales") {
    const { orderList } = await import("./orders.js");
    const rows = await api("sales");
    content = rows.length
      ? orderList(rows, true)
      : empty(
          "receipt",
          "Belum ada penjualan",
          "Pesanan untuk produk toko Anda akan tampil di sini.",
        );
  } else {
    state.mine = await api("products?mine=1");
    content =
      `<div class="spread"><h3 class="view-heading">Produk toko (${state.mine.length})</h3>${button("new-product", "Tambah produk", "", "dark")}</div>` +
      (state.mine.length
        ? state.mine
            .map(
              (p) =>
                `<div class="line-item"><img src="${h(imageURL(p))}" alt=""><div><strong>${h(p.name)}</strong><p class="muted">${money(p.price)} · Stok ${p.stock}</p></div><div class="row"><button type="button" class="icon-btn" data-action="edit-product" data-id="${p.id}" aria-label="Edit ${h(p.name)}" title="Edit">${ico("edit")}</button><button type="button" class="icon-btn" data-action="delete-confirm" data-id="${p.id}" aria-label="Hapus ${h(p.name)}" title="Hapus">${ico("trash")}</button></div></div>`,
            )
            .join("")
        : empty(
            "store",
            "Etalase Anda masih kosong",
            "Tambahkan karya pertama Anda untuk menampilkannya di katalog.",
          ));
  }
  modal(
    "Toko saya",
    `<div class="tab-row" role="tablist"><button role="tab" aria-selected="${tab === "products"}" data-action="shop">Produk saya</button><button role="tab" aria-selected="${tab === "sales"}" data-action="sales">Penjualan</button></div><div class="stack">${content}</div>`,
    true,
  );
}
export function productForm(id) {
  const p = id ? state.mine.find((x) => x.id === Number(id)) : null;
  if (id && !p) throw new Error("Muat ulang data produk.");
  const options = Object.keys(cats)
    .filter((x) => x !== "Semua")
    .map(
      (c) => `<option ${p?.category === c ? "selected" : ""}>${h(c)}</option>`,
    )
    .join("");
  const imgs = Object.entries(presets);
  if (p?.image === "custom") imgs.unshift(["custom", "Foto saat ini"]);
  modal(
    p ? "Edit produk" : "Tambah produk",
    `<form id="product-form" data-id="${p?.id ?? ""}" class="stack"><label class="field">Nama produk<input name="name" required minlength="2" maxlength="90" value="${h(p?.name)}"></label><label class="field">Deskripsi<textarea name="description" required minlength="5" maxlength="1800" rows="3">${h(p?.description)}</textarea></label><label class="field">Kategori<select name="category">${options}</select></label><div class="two"><label class="field">Harga (Rp)<input type="number" name="price" required min="1000" max="100000000" step="1" value="${p?.price ?? ""}"></label><label class="field">Stok tersedia<input type="number" name="stock" required min="0" max="1000000" step="1" value="${p?.stock ?? 1}"></label></div><div class="field">Foto produk<div class="image-choices">${imgs.map(([k, name]) => `<label title="${h(name)}"><input type="radio" name="image" value="${k}" aria-label="${h(name)}" ${(p?.image ?? "mug") === k ? "checked" : ""}><img src="${h(k === "custom" ? imageURL(p) : "/assets/" + k + ".webp")}" alt=""></label>`).join("")}</div></div><label class="field">Atau unggah foto<input name="upload" type="file" accept="image/jpeg,image/png"><small class="muted">JPG atau PNG, maksimal 2 MB dan 5 megapiksel.</small></label><div class="row">${button("shop", "Kembali")}<button class="btn dark" type="submit">Simpan produk</button></div></form>`,
  );
}
export async function saveProduct(form, reload) {
  const d = new FormData(form),
    id = Number(form.dataset.id),
    p = state.mine.find((x) => x.id === id);
  const body = {
    name: d.get("name"),
    description: d.get("description"),
    category: d.get("category"),
    price: Number(d.get("price")),
    stock: Number(d.get("stock")),
    image: d.get("image"),
    version: p?.version ?? 0,
    upload: await fileData(d.get("upload")),
  };
  await api(id ? "products/" + id : "products", id ? "PUT" : "POST", body);
  await reload();
  await shop();
  message("Produk tersimpan.");
}
export function deleteConfirm(id) {
  const p = state.mine.find((x) => x.id === Number(id));
  if (!p) return;
  modal(
    "Hapus produk?",
    `<p class="desc"><strong>${h(p.name)}</strong> akan dihapus dari katalog. Riwayat pesanan tetap tersimpan.</p><div class="row">${button("shop", "Kembali")}${button("delete-product", "Hapus produk", id, "danger")}</div>`,
  );
}
export async function removeProduct(id, reload) {
  const p = state.mine.find((x) => x.id === Number(id));
  if (!p) return;
  await api("products/" + p.id, "DELETE", { version: p.version });
  await reload();
  await shop();
  message("Produk dihapus dari katalog.");
}
