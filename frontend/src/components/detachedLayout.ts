export interface RackLayout {
  cols: number;
  rows: number;
  padX: number;
  padY: number;
  gapX: number;
  gapY: number;
  gaugeSize: number;
  iconSize: number;
  showLabel: boolean;
  labelSize: number;
  labelGap: number;
  nameMaxWidth: number;
  pctSize: number;
  pctCompactSize: number;
  letterSize: number;
  balanceSize: number;
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

/**
 * Computes the grid dimensions and proportional ring/typography metrics for the
 * detached rack so every item fits cleanly at any user-dragged width and height
 * (horizontal strip, vertical column, square grid, or large scaled bubble).
 */
export function computeRackLayout(
  itemCount: number,
  viewportWidth: number,
  viewportHeight: number,
): RackLayout {
  const count = Math.max(1, itemCount);
  const w = Math.max(72, viewportWidth || 116);
  const h = Math.max(72, viewportHeight || 132);
  const minDim = Math.min(w, h);

  const padX = clamp(Math.round(minDim * 0.055), 5, 14);
  const padY = clamp(Math.round(minDim * 0.055), 5, 14);
  const innerW = Math.max(32, w - padX * 2);
  const innerH = Math.max(32, h - padY * 2);

  let bestCols = count;
  let bestRows = 1;
  let bestGapX = 0;
  let bestGapY = 0;
  let bestGauge = 0;
  let bestCellW = innerW;
  let bestCellH = innerH;
  let bestShowLabel = true;
  let bestLabelSize = 10;
  let bestLabelGap = 3;
  let bestEmpty = Number.POSITIVE_INFINITY;

  for (let cols = 1; cols <= count; cols++) {
    const rows = Math.ceil(count / cols);
    const gapX = cols > 1 ? clamp(Math.round(innerW * 0.018), 3, 10) : 0;
    const gapY = rows > 1 ? clamp(Math.round(innerH * 0.025), 3, 10) : 0;
    const cellW = (innerW - (cols - 1) * gapX) / cols;
    const cellH = (innerH - (rows - 1) * gapY) / rows;
    const showLabel = cellH >= 52 && cellW >= 44;
    const labelSize = showLabel ? clamp(Math.round(cellH * 0.105 * 2) / 2, 8.5, 14) : 0;
    const labelGap = showLabel ? clamp(Math.round(cellH * 0.03), 2, 6) : 0;
    const labelReserve = showLabel ? Math.ceil(labelSize * 1.2) + labelGap : 0;
    const gauge = Math.floor(Math.min(cellW * 0.88, cellH - labelReserve - 4));
    const empty = cols * rows - count;

    const better =
      gauge > bestGauge + 1 ||
      (Math.abs(gauge - bestGauge) <= 1 &&
        (empty < bestEmpty || (empty === bestEmpty && cols > bestCols)));

    if (better) {
      bestCols = cols;
      bestRows = rows;
      bestGapX = gapX;
      bestGapY = gapY;
      bestGauge = gauge;
      bestCellW = cellW;
      bestCellH = cellH;
      bestShowLabel = showLabel;
      bestLabelSize = labelSize;
      bestLabelGap = labelGap;
      bestEmpty = empty;
    }
  }

  const gaugeSize = Math.max(24, bestGauge);
  const iconSize = clamp(Math.round(gaugeSize * 0.24), 10, 44);
  const pctSize = clamp(Math.round(gaugeSize * 0.19 * 2) / 2, 8, 28);
  const pctCompactSize = clamp(Math.round(gaugeSize * 0.155 * 2) / 2, 7.5, 22);
  const letterSize = clamp(Math.round(gaugeSize * 0.25 * 2) / 2, 10, 38);
  const balanceSize = clamp(Math.round(gaugeSize * 0.145 * 2) / 2, 7.5, 20);
  const nameMaxWidth = Math.max(28, Math.floor(bestCellW - 4));

  return {
    cols: bestCols,
    rows: bestRows,
    padX,
    padY,
    gapX: bestGapX,
    gapY: bestGapY,
    gaugeSize,
    iconSize,
    showLabel: bestShowLabel,
    labelSize: bestLabelSize,
    labelGap: bestLabelGap,
    nameMaxWidth,
    pctSize,
    pctCompactSize,
    letterSize,
    balanceSize,
  };
}
