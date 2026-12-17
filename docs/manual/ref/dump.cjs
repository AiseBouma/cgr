// Dumps the item types of the designer (frontend/src/widgets.ts) as JSON, for the manual.
const ts = require('/home/claude/extract/cgr/cgr/designer/frontend/node_modules/typescript');
const fs = require('fs');
const src = '/home/claude/extract/cgr/cgr/designer/frontend/src/';
for (const f of ['widgets', 'loading']) {
  let out = ts.transpileModule(fs.readFileSync(src + f + '.ts', 'utf8'), { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2020 } }).outputText;
  out = out.replace("from './loading'", "from './loading.mjs'").replace("from '../../codegen/widgets.js'", "from '/home/claude/extract/cgr/cgr/designer/codegen/widgets.js'");
  fs.writeFileSync('/tmp/ref/' + f + '.mjs', out);
}
import('/tmp/ref/widgets.mjs').then((m) => {
  const defaultHandler = m.defaultHandler;
  fs.writeFileSync('/tmp/ref/types.json', JSON.stringify({
    types: m.TYPES, common: m.COMMON_PROPS, flex: m.FLEX_ITEM_PROPS, theme: m.THEME_COLORS,
    containers: m.CONTAINER_NAMES, input: m.INPUT_NAMES, display: m.DISPLAY_NAMES,
  }, null, 1));
  console.log(m.CONTAINER_NAMES.length, m.INPUT_NAMES.length, m.DISPLAY_NAMES.length);
});
