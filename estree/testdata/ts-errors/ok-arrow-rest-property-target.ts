const f1 = ({ ...a: T }) => a;
const f2 = ({ ...b: [c], d }) => d;
const f3 = ({ ...e: { g } = {} }) => e;
const f4 = async ([{ ...h: i }], { j: { ...k: l } }) => k;
const f5 = ({ ...m: n } = {}, ...o) => o;
const f6 = <T,>({ ...p: q }: T) => p;
