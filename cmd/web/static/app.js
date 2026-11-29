const state = { after: "", cart: new Map() };
const money = (c) => `$${(c / 100).toFixed(2)}`;

async function loadProducts() {
  const res = await fetch(`/api/products?limit=24&after=${encodeURIComponent(state.after)}`);
  if (!res.ok) return;
  const { products } = await res.json();
  const grid = document.getElementById("products");
  for (const p of products) {
    const el = document.createElement("article");
    el.className = "product";
    const name = document.createElement("h3");
    name.textContent = p.name;
    const price = document.createElement("p");
    price.className = "price";
    price.textContent = money(p.price_cents);
    const add = document.createElement("button");
    add.textContent = "Add to cart";
    add.onclick = () => addToCart(p);
    el.append(name, price, add);
    grid.appendChild(el);
  }
  if (products.length) state.after = products[products.length - 1].sku;
}

function addToCart(p) {
  const line = state.cart.get(p.sku) || { product: p, quantity: 0 };
  line.quantity++;
  state.cart.set(p.sku, line);
  renderCart();
}

function renderCart() {
  let count = 0;
  const ul = document.getElementById("cart-lines");
  ul.textContent = "";
  for (const { product, quantity } of state.cart.values()) {
    count += quantity;
    const li = document.createElement("li");
    li.textContent = `${quantity} × ${product.name} — ${money(product.price_cents * quantity)}`;
    ul.appendChild(li);
  }
  document.getElementById("cart-count").textContent = count;
}

async function checkout() {
  const status = document.getElementById("status");
  const items = [...state.cart.values()].map(({ product, quantity }) => ({ sku: product.sku, quantity }));
  const res = await fetch("/api/orders", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ customer_email: document.getElementById("email").value, items }),
  });
  const body = await res.json().catch(() => ({}));
  if (res.ok) {
    status.textContent = `Order #${body.id} placed, total ${money(body.total_cents)}.`;
    state.cart.clear();
    renderCart();
  } else {
    status.textContent = body.error || "Something went wrong, please try again.";
  }
}

document.getElementById("more").onclick = loadProducts;
document.getElementById("cart-button").onclick = () => document.getElementById("cart").showModal();
document.getElementById("close").onclick = () => document.getElementById("cart").close();
document.getElementById("checkout").onclick = checkout;
loadProducts();
