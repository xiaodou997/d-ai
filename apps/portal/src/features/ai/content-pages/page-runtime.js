// Trusted reader behavior shared by the sandbox preview and exported HTML.
// Page documents supply data, never executable handlers.
(function () {
  const slides = Array.from(document.querySelectorAll("[data-page-slide]"));
  const pagination = document.querySelector(".page-pagination");
  const previous = document.querySelector("[data-page-prev]");
  const nextPage = document.querySelector("[data-page-next]");
  const pageSelect = document.querySelector("[data-page-select]");
  const pageStatus = document.querySelector("[data-page-status]");
  const overflowHint = document.querySelector("[data-page-hint]");
  const fullScreen = document.querySelector("[data-fullscreen]");
  const readerError = document.querySelector("[data-reader-error]");
  const dialog = document.querySelector("dialog");
  const embedded = document.body.dataset.embedded === "true";
  let mode = document.body.dataset.readingMode === "slides" ? "slides" : "scroll";
  let currentIndex = 0;

  function announce() {
    if (embedded) parent.postMessage({ type: "dai-content-view-state", mode, id: slides[currentIndex].id }, "*");
  }
  function measureOverflow() {
    const slide = slides[currentIndex];
    overflowHint.hidden = mode !== "slides" || slide.scrollHeight <= slide.clientHeight + 2;
  }
  function visibleIndex() {
    let index = 0;
    slides.forEach(function (slide, i) { if (slide.getBoundingClientRect().top <= innerHeight * .3) index = i; });
    return index;
  }
  function refresh(notify = true) {
    document.documentElement.classList.toggle("is-presenting", mode === "slides");
    slides.forEach(function (slide, index) { slide.hidden = mode === "slides" && index !== currentIndex; });
    pagination.hidden = mode !== "slides";
    document.querySelectorAll("button[data-reading-mode]").forEach(function (button) {
      button.setAttribute("aria-pressed", String(button.dataset.readingMode === mode));
    });
    previous.disabled = currentIndex === 0;
    nextPage.disabled = currentIndex === slides.length - 1;
    pageSelect.value = slides[currentIndex].id;
    pageStatus.textContent = (currentIndex + 1) + " / " + slides.length;
    requestAnimationFrame(measureOverflow);
    if (notify) announce();
  }
  function goTo(index, focus = true) {
    const target = Math.max(0, Math.min(index, slides.length - 1));
    const changed = target !== currentIndex;
    if (changed) {
      document.documentElement.dataset.pageDirection = target > currentIndex ? "forward" : "backward";
      currentIndex = target;
    }
    refresh();
    // Hidden elements have no scroll box; reset only after the new page is shown.
    if (changed) slides[currentIndex].scrollTo({ top: 0, behavior: "instant" });
    if (mode === "scroll") slides[currentIndex].scrollIntoView({ behavior: "instant", block: "start" });
    if (focus) slides[currentIndex].focus({ preventScroll: true });
  }
  function setMode(value, focus = true, id) {
    if (value !== "scroll" && value !== "slides") return;
    const target = slides.findIndex(slide => slide.id === id);
    if (target >= 0) currentIndex = target;
    else if (mode === "scroll" && value === "slides") currentIndex = visibleIndex();
    const changed = mode !== value;
    mode = value;
    refresh();
    if (mode === "slides") window.scrollTo({ top: 0, behavior: "instant" });
    else if (changed || target >= 0 && currentIndex !== 0) slides[currentIndex].scrollIntoView({ behavior: "instant", block: "start" });
    if (focus) slides[currentIndex].focus({ preventScroll: true });
  }
  function navigateTo(id) {
    const target = document.getElementById(id), slide = target?.closest("[data-page-slide]");
    if (!target || !slide) return;
    goTo(slides.indexOf(slide), false);
    target.scrollIntoView({ behavior: "instant", block: "start" });
  }
  document.querySelectorAll("button[data-reading-mode]").forEach(function (button) {
    button.addEventListener("click", function () { setMode(button.dataset.readingMode); });
  });
  previous.addEventListener("click", function () { goTo(currentIndex - 1); });
  nextPage.addEventListener("click", function () { goTo(currentIndex + 1); });
  pageSelect.addEventListener("change", function () { goTo(slides.findIndex(slide => slide.id === pageSelect.value)); });
  document.addEventListener("click", function (event) {
    const link = event.target.closest && event.target.closest("a[href]");
    if (!link || !link.getAttribute("href").startsWith("#")) return;
    event.preventDefault();
    navigateTo(link.getAttribute("href").slice(1));
  });

  // Navigation keys leave forms, tables, links and disclosure controls alone.
  document.addEventListener("keydown", function (event) {
    if (mode !== "slides" || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.isComposing || dialog.open) return;
    if (event.target.closest?.("input,textarea,select,button,a,summary,[contenteditable],.table-scroll") || window.getSelection()?.toString()) return;
    let target;
    if (event.key === "ArrowRight" || event.key === "PageDown" || event.key === " ") target = currentIndex + 1;
    else if (event.key === "ArrowLeft" || event.key === "PageUp") target = currentIndex - 1;
    else if (event.key === "Home") target = 0;
    else if (event.key === "End") target = slides.length - 1;
    else if (event.key === "Escape" && !document.fullscreenElement) { event.preventDefault(); setMode("scroll"); return; }
    if (target === undefined) return;
    event.preventDefault(); goTo(target);
  });
  fullScreen.hidden = !document.fullscreenEnabled;
  fullScreen.addEventListener("click", async function () {
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else await document.documentElement.requestFullscreen();
      readerError.hidden = true;
    } catch {
      readerError.textContent = "浏览器未能进入全屏，可以继续在当前窗口翻页。";
      readerError.hidden = false;
    }
  });
  document.addEventListener("fullscreenchange", function () {
    fullScreen.textContent = document.fullscreenElement ? "退出全屏" : "全屏";
    requestAnimationFrame(measureOverflow);
  });

  document.querySelectorAll("[data-steps]").forEach(function (root) {
    const items = Array.from(root.querySelectorAll("li"));
    const status = root.querySelector(".step-status");
    const next = root.querySelector("[data-next]");
    let count = 1;
    function update() {
      items.forEach(function (item, index) { item.hidden = index >= count; });
      status.textContent = count + " / " + items.length;
      next.disabled = count === items.length;
      requestAnimationFrame(measureOverflow);
    }
    next.addEventListener("click", function () { count = Math.min(count + 1, items.length); update(); });
    root.querySelector("[data-reset]").addEventListener("click", function () { count = 1; update(); });
  });
  document.querySelectorAll("[data-image]").forEach(function (button) {
    button.addEventListener("click", function () {
      const original = button.querySelector("img");
      if (!original) return;
      const image = dialog.querySelector("img");
      image.src = original.src; image.alt = original.alt; dialog.showModal();
    });
  });
  dialog.querySelector("button").addEventListener("click", function () { dialog.close(); });
  document.addEventListener("toggle", function () { requestAnimationFrame(measureOverflow); }, true);
  document.addEventListener("load", function () { requestAnimationFrame(measureOverflow); }, true);
  window.addEventListener("resize", function () { requestAnimationFrame(measureOverflow); });
  let scrollFrame;
  window.addEventListener("scroll", function () {
    if (mode !== "scroll" || scrollFrame) return;
    scrollFrame = requestAnimationFrame(function () {
      scrollFrame = undefined;
      if (mode !== "scroll") return;
      const index = visibleIndex();
      if (index !== currentIndex) { currentIndex = index; announce(); }
    });
  }, { passive: true });
  window.addEventListener("message", function (event) {
    if (event.source !== parent || !embedded) return;
    if (event.data?.type === "dai-content-scroll" && typeof event.data.id === "string") navigateTo(event.data.id);
    else if (event.data?.type === "dai-content-mode") setMode(event.data.mode);
    else if (event.data?.type === "dai-content-init") setMode(event.data.mode, false, event.data.id);
  });
  window.addEventListener("beforeprint", function () {
    slides.forEach(function (slide) { slide.hidden = false; });
    document.querySelectorAll("details").forEach(function (detail) {
      detail.dataset.wasOpen = detail.open ? "1" : "0"; detail.open = true;
    });
  });
  window.addEventListener("afterprint", function () {
    document.querySelectorAll("details").forEach(function (detail) { detail.open = detail.dataset.wasOpen === "1"; });
    refresh();
  });
  refresh(!embedded);
})();
