import en from "./en";
import zhCN from "./zh-CN";

/**
 * The languages the panel offers. To add one, copy locales/en to a folder named after its BCP 47
 * tag, translate the values, and add a line here.
 */
export const languages = {
  en: { name: "English", messages: en },
  "zh-CN": { name: "简体中文", messages: zhCN },
};

export type Language = keyof typeof languages;
export const fallbackLanguage = "en" satisfies Language;
