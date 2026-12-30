// Simple abstract images for the cards, one for each project. The topic of the project
// gives the shapes and the color. The same project and variant always give the same image.

const TOPICS = [
  // [words in the name or description of the project, shapes, hue]
  [/\b(tests?|testing|e2e|cypress|playwright|qa|specs?|coverage|verify)\b/, checks, 155],
  [/\b(login|auth\w*|security|permissions?|passwords?|tokens?|encrypt\w*|vpn|moderation)\b/, rings, 285],
  [/\b(sql|quer(y|ies)|database|db|metrics?|analytics|reports?|stats|dashboards?|charts?|costs?|worklogs?|time.?log)\b/, bars, 230],
  [/\b(merge|mr|prs?|pull|branch\w*|git\w*|commits?|reviews?|rebase|release)\b/, branches, 300],
  [/\b(design\w*|css|sass|tailwind|styles?|ui|ux|themes?|icons?|colou?rs?|layout|components?|figma)\b/, shapes, 340],
  [/\b(shop|webshop|checkout|coupons?|deals?|prices?|cart|orders?|payments?|vouchers?)\b/, tags, 20],
  [/\b(images?|photos?|videos?|media|gallery|thumbnails?|uploads?|youtube|playlist)\b/, hills, 195],
  [/\b(chats?|messages?|telegram|slack|notif\w*|emails?|comments?|bot|voice|tts|audio)\b/, arcs, 250],
  [/\b(docs?|readme|write|notes?|translat\w*|text|article|plan|tickets?|jira|skills?|priorit\w*)\b/, lines, 45],
  [/\b(build|deploy\w*|docker|ci|pipelines?|server|infra\w*|kubernetes|migrat\w*|upgrade|install\w*|api)\b/, blocks, 210],
  [/\b(slow|fast|performance|speed|cache|memory|latency|optimi\w*|search)\b/, pulse, 175],
];
const OTHER = [[waves, 215], [arcs, 260], [shapes, 320], [hills, 170], [blocks, 240]];

function hash(text) {
  let h = 2166136261;
  for (const c of text) h = Math.imul(h ^ c.codePointAt(0), 16777619);
  return h >>> 0;
}

/** Topics of a project, the best one first. Words in the name count more. */
function topicsOf(project) {
  const words = (text) => text.toLowerCase().replace(/[-_./]/g, ' ');
  const count = (text, pattern) => new Set(words(text).match(new RegExp(pattern, 'g'))).size;
  const found = TOPICS.map(([pattern, draw, hue]) => ({ draw, hue, score: 4 * count(project.name, pattern) + count(project.about, pattern) }))
    .filter((topic) => topic.score > 0)
    .sort((x, y) => y.score - x.score);
  const start = hash(project.dir);
  const other = OTHER.map((_, i) => OTHER[(start + i) % OTHER.length]).map(([draw, hue]) => ({ draw, hue }));
  return [...found, ...other].slice(0, 4);
}

function look(project) {
  const topics = topicsOf(project);
  return topics[project.image % topics.length];
}

/** The color of a project, in degrees. Yellow is only for "Needs you". */
export function hue(project) {
  const h = (look(project).hue + (hash(project.dir) % 30) + project.image * 47) % 360;
  return h > 60 && h < 120 ? h + 60 : h;
}

/** Returns SVG text. It contains only numbers and fixed names, never text of the project. */
export function image(project) {
  const random = generator(hash(`${project.dir}:${project.image}`));
  const between = (a, b) => Math.round((a + random() * (b - a)) * 10) / 10;
  const tint = () => 'abc'[Math.floor(random() * 3)];
  return `<svg viewBox="0 0 300 90" preserveAspectRatio="xMidYMax slice" aria-hidden="true">${look(project).draw(between, tint)}</svg>`;
}

function generator(seed) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const range = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join('');
const rect = (x, y, w, h, r, c, more = '') => `<rect class="${c}" x="${x}" y="${y}" width="${w}" height="${h}" rx="${r}" ${more}/>`;
const circle = (x, y, r, c) => `<circle class="${c}" cx="${x}" cy="${y}" r="${r}"/>`;
const path = (d, c, width) => `<path class="${width ? `line ${c}` : c}" d="${d}" ${width ? `stroke-width="${width}"` : ''}/>`;

function checks(n, tint) {
  const size = n(22, 32);
  const shift = n(-size, 0);
  return range(Math.ceil(340 / (size + 6)) * 4, (i) => {
    const columns = Math.ceil(340 / (size + 6));
    const x = shift + (i % columns) * (size + 6);
    const y = 90 - (Math.floor(i / columns) + 1) * (size + 6) + 10;
    if (n(0, 1) < 0.25 + Math.floor(i / columns) * 0.22) return '';
    const box = rect(x, y, size, size, 6, tint());
    return n(0, 1) < 0.4 ? box + path(`M${x + size * 0.28} ${y + size * 0.53}l${size * 0.16} ${size * 0.16}l${size * 0.3} ${-size * 0.34}`, 'd', 3) : box;
  });
}

function rings(n, tint) {
  const y = n(50, 75);
  const step = n(38, 56);
  const r = step * n(0.68, 0.85);
  return range(Math.ceil(340 / step) + 1, (i) => `<circle class="line ${tint()}" cx="${i * step - 10}" cy="${y + (i % 2) * n(6, 14)}" r="${r}" stroke-width="${n(6, 11)}"/>`);
}

function bars(n, tint) {
  const width = n(15, 26);
  const phase = n(0, 6);
  return range(Math.ceil(300 / (width + 5)) + 1, (i) => {
    const h = 26 + 22 * (1 + Math.sin(i * 0.7 + phase)) * n(0.6, 1.1);
    return rect(i * (width + 5) - 3, 90 - h, width, h + 10, 5, tint());
  });
}

function branches(n, tint) {
  const base = n(84, 87); // below the text of the card
  let out = path(`M-5 ${base}H305`, 'b', 5);
  let x = n(5, 30);
  while (x < 280) {
    const w = n(60, 110);
    const y = base - n(27, 33);
    const c = tint();
    out += path(`M${x} ${base}c18 0 14 ${y - base} 32 ${y - base}h${w - 40}c18 0 14 ${base - y} 32 ${base - y}`, c, 5);
    out += circle(x, base, 8, 'c') + circle(x + 32 + (w - 40) / 2, y, 8, 'c');
    x += w + n(25, 50);
  }
  return out;
}

function shapes(n, tint) {
  return range(8, (i) => {
    const x = i * 42 + n(-12, 12);
    const s = n(34, 66);
    const y = 90 - s * n(0.5, 0.95);
    const kind = Math.floor(n(0, 3));
    if (kind === 0) return circle(x + s / 2, y + s / 2, s / 2, tint());
    if (kind === 1) return rect(x, y, s, s, 10, tint(), `transform="rotate(${n(-20, 20)} ${x + s / 2} ${y + s / 2})"`);
    return path(`M${x} ${y + s}a${s} ${s} 0 0 1 ${s} ${-s}v${s}z`, tint());
  });
}

function tags(n, tint) {
  return range(7, (i) => {
    const x = i * 48 - 12 + n(-6, 6);
    const y = n(32, 60);
    const w = n(50, 66);
    return `<g transform="rotate(${n(-24, 24)} ${x + w / 2} ${y + 16})">${rect(x, y, w, 32, 8, tint())}${circle(x + 12, y + 16, 4.5, 'hole')}</g>`;
  });
}

function hills(n, tint) {
  const hill = (top, c) => {
    const a = n(40, 110);
    const b = n(170, 250);
    return path(`M-5 95V${top + 18}Q${a / 2} ${top - 12} ${a} ${top + 10}T${b} ${top + n(0, 14)}T305 ${top}V95z`, c);
  };
  return circle(n(60, 240), n(24, 36), n(12, 19), 'c') + hill(n(34, 42), 'a') + hill(n(50, 56), 'b') + hill(n(68, 74), 'c');
}

function arcs(n) {
  const x = n(40, 260);
  const step = n(24, 32);
  return range(9, (i) => circle(x, 96, (9 - i) * step, 'abc'[i % 3]));
}

function lines(n, tint) {
  return range(4, (row) => {
    let x = n(-30, 0);
    let out = '';
    while (x < 300) {
      const w = n(24, 90);
      if (n(0, 1) < 0.9 - (3 - row) * 0.13) out += rect(x, 12 + row * 20, w, 11, 5.5, tint());
      x += w + 8;
    }
    return out;
  });
}

function blocks(n, tint) {
  const w = n(40, 52);
  return range(3, (row) => range(Math.ceil(320 / w) + 1, (i) => (n(0, 1) < 0.95 - row * 0.32
    ? rect(i * w - (row % 2) * (w / 2) - 6, 90 - (row + 1) * 25 + 4, w - 5, 20, 5, tint())
    : '')));
}

function pulse(n) {
  const wave = (y, c) => {
    let d = `M-5 ${y}`;
    let x = -5;
    while (x < 300) {
      const flat = n(20, 50);
      const h = n(14, 30);
      d += `h${flat}l8 ${-h}l10 ${h * 1.6}l8 ${-h * 0.6}`;
      x += flat + 26;
    }
    return path(`${d}V95H-5z`, c);
  };
  return wave(n(34, 42), 'a') + wave(n(56, 62), 'b') + wave(n(76, 82), 'c');
}

function waves(n) {
  return range(4, (i) => {
    const y = 22 + i * 18;
    const w = n(60, 100);
    const h = n(12, 22);
    const start = -n(0, w);
    return path(`M${start} 95V${y}q${w / 2} ${-h} ${w} 0${range(6, () => `t${w} 0`)}V95z`, 'abca'[i]);
  });
}
