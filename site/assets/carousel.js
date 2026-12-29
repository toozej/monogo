(() => {
  const carousel = document.getElementById('carousel');
  const slides = Array.from(carousel.querySelectorAll('.app-slide'));
  const jumps = Array.from(document.querySelectorAll('.app-jump'));
  const position = document.getElementById('position');
  const status = document.getElementById('carousel-status');
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
  let active = -1;
  let requested = null;
  let settleTimer;

  function select(index) {
    if (active === index) return;
    active = index;
    slides.forEach((slide, i) => slide.classList.toggle('is-active', i === index));
    jumps.forEach((jump, i) => {
      if (i === index) jump.setAttribute('aria-current', 'true');
      else jump.removeAttribute('aria-current');
    });
    position.textContent = `${index + 1} / ${slides.length}`;
    status.textContent = `${slides[index].getAttribute('aria-label')}, app ${index + 1} of ${slides.length}`;
  }

  function center(index, animate = true) {
    const slide = slides[index];
    // offsetLeft is independent of the visual scale applied to nearby slides.
    const left = slide.offsetLeft - (carousel.clientWidth - slide.offsetWidth) / 2;
    requested = index;
    select(index);
    carousel.scrollTo({ left, behavior: animate && !reducedMotion.matches ? 'smooth' : 'auto' });
  }

  function move(delta) {
    center((active + delta + slides.length) % slides.length);
  }

  function nearest() {
    const middle = carousel.scrollLeft + carousel.clientWidth / 2;
    return slides.reduce((best, slide, index) => {
      const distance = Math.abs(slide.offsetLeft + slide.offsetWidth / 2 - middle);
      const bestSlide = slides[best];
      const bestDistance = Math.abs(bestSlide.offsetLeft + bestSlide.offsetWidth / 2 - middle);
      return distance < bestDistance ? index : best;
    }, 0);
  }

  // Native scroll snapping handles touch and trackpad gestures. A short delay
  // also works in browsers that do not implement the scrollend event.
  carousel.addEventListener('scroll', () => {
    window.clearTimeout(settleTimer);
    if (requested === null) select(nearest());
    settleTimer = window.setTimeout(() => {
      requested = null;
      select(nearest());
    }, 150);
  }, { passive: true });
  for (const type of ['pointerdown', 'touchstart', 'wheel']) {
    carousel.addEventListener(type, () => { requested = null; }, { passive: true });
  }

  document.getElementById('previous').addEventListener('click', () => move(-1));
  document.getElementById('next').addEventListener('click', () => move(1));
  carousel.addEventListener('keydown', (event) => {
    if (event.target !== carousel) return;
    switch (event.key) {
      case 'ArrowLeft': move(-1); break;
      case 'ArrowRight': move(1); break;
      case 'Home': center(0); break;
      case 'End': center(slides.length - 1); break;
      default: return;
    }
    event.preventDefault();
  });
  slides.forEach((slide, index) => {
    const demo = slide.querySelector('.demo-trigger');
    // Safari does not focus buttons on tap.
    demo.addEventListener('click', () => demo.focus({ preventScroll: true }));
    slide.querySelector('.avatar-stage').addEventListener('click', () => center(index));
  });
  jumps.forEach((jump, index) => jump.addEventListener('click', (event) => {
    event.preventDefault();
    history.replaceState(null, '', jump.getAttribute('href'));
    center(index);
    carousel.focus({ preventScroll: true });
    carousel.scrollIntoView({ block: 'center', behavior: reducedMotion.matches ? 'auto' : 'smooth' });
  }));
  function selectHash() {
    const index = slides.findIndex((slide) => `#${slide.id}` === window.location.hash);
    if (index >= 0) center(index, false);
  }
  window.addEventListener('hashchange', selectHash);
  window.addEventListener('resize', () => center(active, false));
  carousel.classList.add('enhanced');
  document.querySelector('.carousel-controls').hidden = false;
  const starter = slides.findIndex(slide => slide.id === 'app-golang-starter');
  center(Math.max(0, starter), false);
  selectHash();
})();
