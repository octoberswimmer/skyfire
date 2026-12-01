function f1(...[a, b]: [number, number]) {}
const f2 = (...{ c }: { c: number }) => c;
function f3(...[d]?: number[]) {}
declare function f4(...[e]: string[]): void;
class C { m(...[g]: unknown[]) {} }
const f5 = ([...h]: number[], [i, ...j]) => h;
const f6 = (this: Window, k: number) => k;
const f7 = (this) => 1;
