export function el(tag, text, cls) {
  const node = document.createElement(tag);
  if (text != null) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}
export function row(title, detail, action) {
  const item = el('div', null, 'pref-row');
  const info = el('div');
  info.append(el('strong',title),el('p',detail));
  item.append(info);
  if (action) item.append(action);
  return item;
}
