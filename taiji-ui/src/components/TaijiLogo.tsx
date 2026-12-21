// Exact 5x7 pixel-block TAIJI logo ported from taiji-tui/src/taiji_block_logo.cpp.

const LETTERS: number[][] = [
  [0x1f, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04], // T
  [0x0e, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11], // A
  [0x1f, 0x04, 0x04, 0x04, 0x04, 0x04, 0x1f], // I
  [0x01, 0x01, 0x01, 0x01, 0x11, 0x11, 0x0e], // J
  [0x1f, 0x04, 0x04, 0x04, 0x04, 0x04, 0x1f], // I
];

const GLYPH_W = 5;
const GLYPH_H = 7;
const GLYPH_GAP = 1;

export function TaijiLogo() {
  const cols = LETTERS.length * GLYPH_W + (LETTERS.length - 1) * GLYPH_GAP;
  const cell = 10;
  const width = cols * cell + cell;
  const height = GLYPH_H * cell + cell;

  const rects: { x: number; y: number; key: string }[] = [];
  LETTERS.forEach((glyph, letterIdx) => {
    const baseX = letterIdx * (GLYPH_W + GLYPH_GAP);
    for (let row = 0; row < GLYPH_H; row++) {
      for (let col = 0; col < GLYPH_W; col++) {
        const bit = GLYPH_W - 1 - col;
        if (((glyph[row] >> bit) & 1) !== 0) {
          rects.push({
            x: (baseX + col) * cell,
            y: row * cell,
            key: `${letterIdx}-${row}-${col}`,
          });
        }
      }
    }
  });

  return (
    <div className="taiji-logo-wrap" aria-label="TAIJI">
      <svg
        className="taiji-logo-svg"
        viewBox={`0 0 ${width} ${height}`}
        width={width}
        height={height}
        role="img"
        aria-label="TAIJI"
      >
        <defs>
          <linearGradient id="taijiLogoGrad" x1="0%" y1="100%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="var(--logo-bottom)" />
            <stop offset="35%" stopColor="var(--logo-mid)" />
            <stop offset="70%" stopColor="var(--accent)" />
            <stop offset="100%" stopColor="var(--logo-top)" />
          </linearGradient>
        </defs>
        <g fill="var(--logo-shadow)">
          {rects.map((r) => (
            <rect key={`s-${r.key}`} x={r.x + 3} y={r.y + 3} width={cell - 1} height={cell - 1} rx={1.5} />
          ))}
        </g>
        <g fill="url(#taijiLogoGrad)">
          {rects.map((r) => (
            <rect key={`f-${r.key}`} x={r.x} y={r.y} width={cell - 1} height={cell - 1} rx={1.5} />
          ))}
        </g>
      </svg>
    </div>
  );
}
