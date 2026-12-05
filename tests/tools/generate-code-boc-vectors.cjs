// Development-only oracle. Install @ton/core@0.63.1 outside the repository with
// --ignore-scripts, then pass its absolute module directory as argv[2].
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const modulePath = process.argv[2] || '@ton/core';
const { Cell, beginCell } = require(modulePath);
const version = require(path.join(modulePath, 'package.json')).version;
if (version !== '0.63.1') throw new Error('Unexpected oracle version');

// Public code-only fixture from the pinned official TON catalog, not account
// storage or a message body. The original repository MIT license is retained.
const libraryBOC = Buffer.from('b5ee9c72010101010023000842022498bd63f3e9cc2c20c79abe58899a4816ea156855b8d4fcd47cda4bae9e911a', 'hex');
const library = Cell.fromBoc(libraryBOC)[0];
const leaf = beginCell().storeUint(0xaa, 8).endCell();
const branch = beginCell().storeUint(7, 3).storeRef(leaf).endCell();
const roots = {
  empty: beginCell().endCell(),
  aligned: beginCell().storeUint(0x42, 8).endCell(),
  seven_bits: beginCell().storeUint(0x5a, 7).endCell(),
  max_bits: beginCell().storeUint((1n << 1023n) - 1n, 1023).endCell(),
  shared_dag: beginCell().storeUint(3, 2).storeRef(leaf).storeRef(branch).endCell(),
  four_refs: [1, 2, 3, 4].reduce((builder, n) => builder.storeRef(beginCell().storeUint(n, 8).endCell()), beginCell()).endCell(),
  library_reference: library,
  library_child: beginCell().storeRef(library).endCell(),
};
const vectors = [];
for (const [name, root] of Object.entries(roots)) {
  const unique = new Map();
  const visit = cell => { const hash = cell.hash().toString('hex'); if (!unique.has(hash)) { unique.set(hash, cell); cell.refs.forEach(visit); } };
  visit(root);
  for (const idx of [false, true]) for (const crc32 of [false, true]) {
    const boc = root.toBoc({ idx, crc32 });
    vectors.push({ name: `${name}_idx${Number(idx)}_crc${Number(crc32)}`, boc: boc.toString('base64'),
      expected: { code_hash: root.hash().toString('hex'), cell_count: unique.size, byte_length: boc.length,
        depth: root.depth(), library_references: [...unique.values()].filter(c => c.isExotic).length,
        root_library_hash: name === 'library_reference' ? '2498bd63f3e9cc2c20c79abe58899a4816ea156855b8d4fcd47cda4bae9e911a' : null } });
  }
}
const result = { dataset: 'synthetic-and-public-code-only-v1', oracle: { package: '@ton/core', version },
  upstream: { revision: '7dc57067d85c95dc25c09ccaaf108eaba62f6303', path: 'data/telemint/telegram_gift_nft_item/testdata/TelegramGiftNftItem.boc',
    sha256: crypto.createHash('sha256').update(libraryBOC).digest('hex') }, vectors };
const out = path.resolve(__dirname, '../fixtures/ton-code-boc/vectors.json');
fs.mkdirSync(path.dirname(out), { recursive: true });
fs.writeFileSync(out, JSON.stringify(result, null, 2) + '\n');
process.stdout.write(JSON.stringify({ oracle: version, vectors: vectors.length }) + '\n');
