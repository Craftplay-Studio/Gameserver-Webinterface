// Shows name, logo and color before they are saved.
(function () {
  const box = document.getElementById('look'), color = box.querySelector('[name=color]'), name = box.querySelector('[name=name]');
  const preview = box.querySelector('.preview'), swatches = [...box.querySelectorAll('.sw button')];
  const light = hex => [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map(c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
    .reduce((s, c, i) => s + c * [0.2126, 0.7152, 0.0722][i], 0);
  function paint() {
    const c = color.value.trim().toLowerCase();
    swatches.forEach(b => b.setAttribute('aria-pressed', b.value === c));
    if (!/^#[0-9a-f]{6}$/.test(c)) return;
    preview.style.setProperty('--accent', c);
    preview.style.setProperty('--on', light(c) > 0.19 ? '#0d1416' : '#ffffff');
  }
  swatches.forEach(b => b.addEventListener('click', () => { color.value = b.value; paint(); }));
  color.addEventListener('input', paint);
  name.addEventListener('input', () => { preview.querySelector('.brandline span').textContent = name.value.trim() || name.placeholder; });
  box.querySelector('[type=file]').addEventListener('change', e => {
    const f = e.target.files[0];
    if (!f) return;
    const r = new FileReader();
    r.onload = () => box.querySelectorAll('img.logo').forEach(i => { i.src = r.result; });
    r.readAsDataURL(f);
  });
})();
