// The site's fonts, cut after the build to the characters they show (postbuild.mjs): Geist and Geist Mono
// to every character in the pages and scripts, Source Serif 4 to those in .serif text, its only use. Each
// file is renamed from its new contents, so /_astro/* can still be cached for a year.
//
// Source Serif 4's licence reserves the name "Source": a cut copy is a Modified Version, which may not
// use it. Its names become "Browserfriend Serif"; the copyright and trademark notices stay word for word.
import { createHash } from "node:crypto";
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import subsetFont from "subset-font";

const FONTS = [
  { family: "Geist" },
  { family: "Geist Mono" },
  {
    family: "Source Serif 4",
    onlySerifText: true,
    renames: [
      ["Source Serif 4", "Browserfriend Serif"],
      ["SourceSerif4", "BrowserfriendSerif"],
    ],
  },
];

// Name IDs kept word for word: the copyright notice and the trademark notice.
const NOTICES = new Set([0, 7]);

// The characters in .serif text (a span of plain text), and the space.
function serifCharacters(html) {
  const text = [...html.matchAll(/class="serif"[^>]*>([^<]*)</g)].map((match) => match[1]).join("");

  return [...new Set(` ${text}`)].join("");
}

const kilobytes = (bytes) => `${(bytes / 1024).toFixed(1)} KB`;

// An sfnt's tables, by tag.
function readTables(sfnt) {
  const tables = new Map();

  for (let i = 0; i < sfnt.readUInt16BE(4); i++) {
    const at = 12 + 16 * i;
    const offset = sfnt.readUInt32BE(at + 8);

    tables.set(
      sfnt.toString("latin1", at, at + 4),
      sfnt.subarray(offset, offset + sfnt.readUInt32BE(at + 12)),
    );
  }

  return tables;
}

function checksum(data) {
  const padded = Buffer.concat([data, Buffer.alloc((4 - (data.length % 4)) % 4)]);
  let sum = 0;

  for (let at = 0; at < padded.length; at += 4) sum = (sum + padded.readUInt32BE(at)) >>> 0;

  return sum;
}

// An sfnt from its tables, with the table directory and every checksum worked out again.
function writeSfnt(version, tables) {
  const tags = [...tables.keys()].toSorted();
  const power = 2 ** Math.floor(Math.log2(tags.length));
  const header = Buffer.alloc(12 + 16 * tags.length);

  header.writeUInt32BE(version, 0);
  header.writeUInt16BE(tags.length, 4);
  header.writeUInt16BE(power * 16, 6);
  header.writeUInt16BE(Math.log2(power), 8);
  header.writeUInt16BE(tags.length * 16 - power * 16, 10);

  const bodies = [];
  let offset = header.length;

  tags.forEach((tag, i) => {
    const data = tag === "head" ? Buffer.from(tables.get(tag)).fill(0, 8, 12) : tables.get(tag);
    const at = 12 + 16 * i;

    header.write(tag, at, "latin1");
    header.writeUInt32BE(checksum(data), at + 4);
    header.writeUInt32BE(offset, at + 8);
    header.writeUInt32BE(data.length, at + 12);
    bodies.push(data, Buffer.alloc((4 - (data.length % 4)) % 4));
    offset += data.length + ((4 - (data.length % 4)) % 4);
  });

  const sfnt = Buffer.concat([header, ...bodies]);
  const head = header.readUInt32BE(12 + 16 * tags.indexOf("head") + 8);

  sfnt.writeUInt32BE((0xb1b0afba - checksum(sfnt)) >>> 0, head + 8);

  return sfnt;
}

// The name table with each rename applied to every name but the notices. Windows and Unicode names are
// UTF-16BE; Mac names are single bytes.
function renamed(name, renames) {
  const count = name.readUInt16BE(2);
  const strings = name.readUInt16BE(4);
  const records = [];

  for (let i = 0; i < count; i++) {
    const at = 6 + 12 * i;
    const [platform, encoding, language, id, length, offset] = [0, 2, 4, 6, 8, 10].map((field) =>
      name.readUInt16BE(at + field),
    );
    const bytes = name.subarray(strings + offset, strings + offset + length);
    const wide = platform !== 1;
    let text = wide ? Buffer.from(bytes).swap16().toString("utf16le") : bytes.toString("latin1");

    if (!NOTICES.has(id)) for (const [from, to] of renames) text = text.replaceAll(from, to);

    if (!NOTICES.has(id) && /Source/.test(text)) throw new Error(`fonts: name ${id} still says "${text}"`);

    const encoded = wide ? Buffer.from(text, "utf16le").swap16() : Buffer.from(text, "latin1");

    records.push({ platform, encoding, language, id, encoded });
  }

  const table = Buffer.alloc(6 + 12 * records.length);
  let offset = 0;

  table.writeUInt16BE(0, 0);
  table.writeUInt16BE(records.length, 2);
  table.writeUInt16BE(table.length, 4);
  records.forEach((record, i) => {
    const at = 6 + 12 * i;

    [record.platform, record.encoding, record.language, record.id, record.encoded.length, offset].forEach(
      (value, field) => table.writeUInt16BE(value, at + 2 * field),
    );
    offset += record.encoded.length;
  });

  return Buffer.concat([table, ...records.map((record) => record.encoded)]);
}

// One font cut to the characters, renamed if its licence asks, as WOFF2.
async function cut(font, characters, renames) {
  if (!renames) return subsetFont(font, characters, { targetFormat: "woff2" });

  const sfnt = await subsetFont(font, characters, { targetFormat: "sfnt" });
  const tables = readTables(sfnt);

  tables.set("name", renamed(tables.get("name"), renames));

  return subsetFont(writeSfnt(sfnt.readUInt32BE(0), tables), characters, { targetFormat: "woff2" });
}

// Cuts every font the pages use to the characters in them, and returns each old file name with its new one.
export async function cutFonts(root, pages, characters, logger) {
  const html = pages.map((page) => page.html).join("");
  const files = [];

  for (const { family, onlySerifText, renames } of FONTS) {
    const face = new RegExp(`font-family:"?${family}-[0-9a-f]+"?;src:url\\("/_astro/fonts/([^"]+)"`);
    const oldName = html.match(face)?.[1];

    if (!oldName) throw new Error(`fonts: no ${family} @font-face in the pages`);

    const font = readFileSync(join(root, "_astro/fonts", oldName));
    const shown = onlySerifText ? serifCharacters(html) : characters;
    const smaller = await cut(font, shown, renames);
    const newName = `${createHash("sha256").update(smaller).digest("hex").slice(0, 16)}.woff2`;

    writeFileSync(join(root, "_astro/fonts", newName), smaller);
    rmSync(join(root, "_astro/fonts", oldName));
    logger.info(
      `${family} cut to ${shown.length} characters: ${kilobytes(font.length)} to ${kilobytes(smaller.length)}`,
    );
    files.push([oldName, newName]);
  }

  return files;
}
