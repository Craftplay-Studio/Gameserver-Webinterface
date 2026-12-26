// Closes the menu behind the name with a click elsewhere or Escape.
const me = document.querySelector('details.me');
if (me) {
  document.addEventListener('click', e => { if (!me.contains(e.target)) me.open = false; });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && me.open) { me.open = false; me.querySelector('summary').focus(); }
  });
}
