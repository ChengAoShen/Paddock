// Strings: English in the code, Chinese from the table below (zh-CN is the
// default where the system's language is Chinese; Settings can choose).
// t("Approve {0}", n) fills {0}, {1}… in either language.

import { zh } from "./zh";

let lang: "zh" | "en" = /^zh/i.test(navigator.language) ? "zh" : "en";

export function setLanguage(l: string | undefined, system?: string) {
  const pick = l === "zh" || l === "en" ? l : /^zh/i.test(system || navigator.language) ? "zh" : "en";
  lang = pick;
  document.documentElement.lang = pick === "zh" ? "zh-CN" : "en";
}

export const language = () => lang;

export function t(s: string, ...args: (string | number)[]): string {
  let out = lang === "zh" ? zh[s] ?? s : s;
  if (args.length) out = out.replace(/\{(\d+)\}/g, (_: string, i: string) => String(args[+i] ?? ""));
  return out;
}
