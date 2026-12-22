// A stylesheet a route loads itself: `import planCss from '…/plan.css' with { loader: 'file' }` is the address of the file
// under its fingerprinted name; core/styles.ts links it.
declare module '*.css' {
  const href: string;
  export default href;
}
