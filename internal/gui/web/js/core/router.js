// Views register by name and navigate with go(). Going through a name keeps
// the view modules from importing each other in circles.

const routes = new Map();

export function route(name, fn) {
  routes.set(name, fn);
}

export function go(name, ...args) {
  const fn = routes.get(name);
  if (!fn) throw new Error(`no view named ${name}`);
  return fn(...args);
}
