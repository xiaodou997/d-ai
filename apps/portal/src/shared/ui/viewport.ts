// A calendar may be taller than the space above or below its input. Allow
// Popper to shift it within the viewport while its body remains scrollable.
export const viewportPopperOptions = {
  strategy: "fixed" as const,
  modifiers: [{
    name: "preventOverflow",
    options: { altAxis: true, tether: false, padding: 12, rootBoundary: "viewport" }
  }]
};
