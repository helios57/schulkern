// Style gate (FRONTEND-AND-UX §1; `npm run check:sheets -w frontend`): a page may use a class only where its stylesheet is loaded.
// The sheets of angular.json (tokens, sk, app) are always there; every other sheet of src/styles is loaded by a route
// (loadStyles in its resolve), beside a dynamic import, or by the part itself that uses it. The gate fails when
//   - a page uses a class of a sheet that neither its route nor a parent route in the same file loads;
//   - two such sheets define the same class: the look would depend on the way through the app;
//   - a rule of such a sheet names no class of its own, only classes of the sheets that are always there or plain tags
//     (".sk-card {…}", "h2 {…}"): it would restyle every other page once its area was opened;
//   - such a sheet has an @import or a relative url(): it is linked as it is, under another address.
// "Class" stands for a sk-* class or element. One sheet styles by a data-* attribute instead (BY_ATTRIBUTE), which then counts
// as its class. The gate reads the source: a class counts as used when its name stands in the template or the code of the page or of anything the page imports.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const app = join(root, 'src', 'app');
const problems = [];

/** The sheet that styles what carries an attribute, also of the primitives (.sk-slot[data-colour]): the attribute is its own. */
const BY_ATTRIBUTE = new Map([['calendars-and-colours.css', 'data-colour']]);

const comments = /\/\*[\s\S]*?\*\/|<!--[\s\S]*?-->/g;
const classesOf = (css) => new Set([...css.replace(comments, '').matchAll(/(?<![\w-])sk-[\w-]+/g)].map((m) => m[0]));
/** The selectors of a stylesheet, one per comma, also of the rules inside @media and the like; not the steps of @keyframes. */
function selectorsOf(css) {
  const found = [];
  const open = []; // per open brace: whether style rules may stand inside
  let text = '';
  for (const c of css.replace(comments, '')) {
    if (c === '{') {
      const prelude = text.trim();
      const at = prelude.startsWith('@');
      if (!at && open.every((inside) => inside)) found.push(...prelude.split(/,(?![^([]*[)\]])/).map((s) => s.trim()));
      open.push(at && !/^@(font-face|keyframes|property)/.test(prelude));
      text = '';
    } else if (c === '}' || c === ';') {
      if (c === '}') open.pop();
      text = '';
    } else text += c;
  }
  return found;
}
const options = JSON.parse(readFileSync(join(root, 'angular.json'), 'utf8')).projects.schulkern.architect.build.options;
const always = new Set(options.styles.map((s) => basename(s.input ?? s)));
const base = new Set();
const sheets = new Map(); // sheet -> its own classes
const texts = new Map();
for (const name of readdirSync(join(root, 'src', 'styles')).filter((n) => n.endsWith('.css'))) {
  const text = readFileSync(join(root, 'src', 'styles', name), 'utf8');
  const classes = classesOf(text);
  if (always.has(name)) classes.forEach((c) => base.add(c));
  else {
    if (BY_ATTRIBUTE.has(name)) classes.add(BY_ATTRIBUTE.get(name));
    sheets.set(name, classes);
    texts.set(name, text);
  }
}
for (const [name, text] of texts) {
  const own = [...sheets.get(name)].filter((c) => !base.has(c));
  for (const selector of selectorsOf(text))
    if (!own.some((c) => new RegExp(`(?<![\\w-])${c}(?![\\w-])`).test(selector)))
      problems.push(
        `${name}: "${selector}" names no class of this sheet and would restyle other pages: add one, or move it to app.css`,
      );
  for (const [, address] of text.replace(comments, '').matchAll(/(?:url\(|@import)\s*["']?([^"')\s]*)/g))
    if (!/^(\/|data:|#)/.test(address))
      problems.push(`${name}: the address ${address} is relative; the sheet is linked from another place`);
  if (/@import/.test(text.replace(comments, '')))
    problems.push(`${name}: @import does not work in a sheet a route loads`);
}
const home = new Map(); // class -> its sheet
for (const [name, classes] of sheets)
  for (const c of classes) {
    if (base.has(c)) continue;
    if (home.has(c))
      problems.push(`${c} is defined in ${home.get(c)} and in ${name}: rename one, or move it to app.css`);
    home.set(c, name);
  }

const files = new Map();
/** What a source file holds: static imports by local name, its text with its template, the syntax tree. */
function read(path) {
  if (files.has(path)) return files.get(path);
  const source = ts.createSourceFile(path, readFileSync(path, 'utf8'), ts.ScriptTarget.Latest, true);
  const file = {
    path,
    source,
    text: source.text.replace(comments, ''),
    uses: null,
    imports: new Map(),
    css: new Map(),
    dynamic: [],
  };
  files.set(path, file);
  for (const node of source.statements) {
    if (!ts.isImportDeclaration(node) && !ts.isExportDeclaration(node)) continue;
    const from = node.moduleSpecifier?.text;
    if (!from?.startsWith('.')) continue;
    if (from.endsWith('.css')) file.css.set(node.importClause.name.text, basename(from));
    const target = resolve(dirname(path), `${from}.ts`);
    if (!existsSync(target) || node.importClause?.isTypeOnly) continue;
    const names = node.importClause?.namedBindings?.elements?.map((e) => e.name.text) ?? ['*'];
    names.forEach((name) => file.imports.set(name, target));
  }
  const visit = (node) => {
    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
      const target = resolve(dirname(path), `${node.arguments[0].text}.ts`);
      if (existsSync(target)) file.dynamic.push({ target, node });
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  const template = file.text.match(/templateUrl:\s*'([^']+)'/);
  if (template) file.text += readFileSync(resolve(dirname(path), template[1]), 'utf8').replace(comments, '');
  return file;
}

/** The sheets named by loadStyles(…) inside a node; an identifier stands for the constant of the file. */
function loaded(file, node, into = new Set()) {
  const visit = (n) => {
    if (ts.isCallExpression(n) && n.expression.getText() === 'loadStyles')
      n.arguments.forEach((a) => into.add(file.css.get(a.getText())));
    ts.forEachChild(n, visit);
  };
  visit(node);
  if (ts.isIdentifier(node))
    for (const s of file.source.statements)
      if (ts.isVariableStatement(s))
        for (const d of s.declarationList.declarations) if (d.name.getText() === node.text) visit(d);
  return into;
}

/** The sheets a node of a file gets: the resolvers of its route and of the routes around it, or its own statement. */
function around(file, node) {
  const into = new Set();
  for (let n = node; n; n = n.parent) {
    if (ts.isObjectLiteralExpression(n))
      for (const p of n.properties)
        if (ts.isPropertyAssignment(p) && p.name.getText() === 'resolve') loaded(file, p.initializer, into);
    if (ts.isVariableStatement(n) || ts.isExpressionStatement(n)) loaded(file, n, into);
  }
  return into;
}

/** The sheets a file links itself and the names in it that belong to a sheet of a route: most files belong to many pages, and are searched once. */
function usesOf(file) {
  return (file.uses ??= {
    own: loaded(file, file.source),
    names: [...new Set([...file.text.matchAll(/(?<![\w-])((?:sk|data)-[\w-]+)/g)].map((m) => m[1]))].filter((n) =>
      home.has(n),
    ),
  });
}

const isRoutes = (path) => path.endsWith('.routes.ts');
/** Checks a page: the classes of everything it imports against the sheets it gets. */
function check(page, got) {
  const seen = new Set();
  const visit = (path) => {
    if (seen.has(path) || isRoutes(path)) return;
    seen.add(path);
    const file = read(path);
    // A part that links its sheet itself (the calendar of ui/date-input.ts) needs none of its page.
    const { own, names } = usesOf(file);
    for (const name of names) {
      const sheet = home.get(name);
      if (!got.has(sheet) && !own.has(sheet)) missing.add(`${sheet} (${name})`);
    }
    for (const target of file.imports.values()) visit(target);
    // A part the page loads on demand: with the page's sheets and those loaded beside it.
    for (const { target, node } of file.dynamic) {
      if (!seen.has(target)) check(target, new Set([...got, ...own, ...around(file, node)]));
      seen.add(target);
    }
  };
  const missing = new Set();
  visit(page);
  for (const m of missing)
    problems.push(`${page.slice(root.length + 1).replaceAll('\\', '/')} uses ${m}, which its route does not load`);
}

const walk = (dir) =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  );
let pages = 0;
for (const path of walk(app).filter(isRoutes)) {
  const file = read(path);
  const visit = (node) => {
    if (ts.isPropertyAssignment(node) && node.name.getText() === 'component') {
      const target = file.imports.get(node.initializer.getText());
      if (target) check(target, around(file, node), ++pages);
    }
    ts.forEachChild(node, visit);
  };
  visit(file.source);
  for (const { target, node } of file.dynamic) if (!isRoutes(target)) check(target, around(file, node), ++pages);
}
if (pages === 0 || sheets.size === 0) problems.push('not measured: no page or no stylesheet of a route found');
if (problems.length > 0) {
  console.error([...new Set(problems)].map((p) => `sheets: ${p}`).join('\n'));
  process.exit(1);
}
console.log(`sheets: ok (${pages} pages, ${sheets.size} stylesheets loaded by routes)`);
