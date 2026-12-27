// Closes the menu behind the name with a click elsewhere or Escape.
const me = document.querySelector('details.me');
if (me) {
  document.addEventListener('click', e => { if (!me.contains(e.target)) me.open = false; });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && me.open) { me.open = false; me.querySelector('summary').focus(); }
  });
}
// Without a picture the name of the game below it shows.
for (const img of document.querySelectorAll('.cover img, .g img, .hero > img')) {
  if (img.complete && !img.naturalWidth) img.remove();
  else img.addEventListener('error', () => img.remove());
}
