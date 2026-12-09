// followViewport keeps the app the height of what is on screen, as a native
// app is. Safari on iOS ignores `interactive-widget=resizes-content`: the
// on-screen keyboard does not shrink the page, it slides the whole page up
// under it, which takes the top bar off screen and leaves the page loose to
// be dragged. The app's height (--app-h, read by Shell) follows the visual
// viewport instead, so the composer rests on the keyboard and nothing above
// it moves, and the slide Safari made anyway is undone. Elsewhere the visual
// viewport is the window and nothing changes.
export function followViewport() {
  const vv = window.visualViewport;
  if (!vv) return;
  const root = document.documentElement;
  let last = -1;
  const sync = () => {
    // A pinch zoom shrinks the visual viewport too: the page keeps its size
    // and may be panned while zoomed.
    const zoomed = vv.scale > 1.01;
    const h = Math.round(zoomed ? window.innerHeight : vv.height);
    if (h !== last) {
      last = h;
      root.style.setProperty("--app-h", `${h}px`);
    }
    if (!zoomed && (window.scrollY !== 0 || window.scrollX !== 0)) window.scrollTo(0, 0);
  };
  vv.addEventListener("resize", sync);
  vv.addEventListener("scroll", sync);
  sync();
}
