import { openJob } from "./pipeline.mjs";

const a = await openJob((n) => console.log("A:", n));
const b = await openJob((n) => console.log("B:", n));
a.addStageSeconds(3);
b.addStageSeconds(2);
a.addStageSeconds(4);
console.log("A average:", a.averageStageSeconds());
