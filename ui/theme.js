// Runs before the first paint, so a dark window never flashes white.
{
  const t = localStorage.theme;
  if (t === 'dark' || t === 'light') document.documentElement.dataset.theme = t;
}
