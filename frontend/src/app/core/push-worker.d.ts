// The service worker (public/push-worker.js) as text, for the test that runs it: `import … with { loader: 'text' }`.
declare module '*/kept.js' {
  const source: string;
  export default source;
}

declare module '*/push-worker.js' {
  const source: string;
  export default source;
}
