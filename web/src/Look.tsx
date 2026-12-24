import { useId } from "react";
import { Modal } from "./adminUi";
import { interfaces, themes, type Interface, type Theme } from "./appearance";
import { language, languages, setLanguage, t, type Language } from "./i18n";
import "./guide.css";

interface Appearance {
  theme: Theme;
  onTheme: (theme: Theme) => void;
  look: Interface;
  onLook: (look: Interface) => void;
}

/** The interface styles side by side, each with a small picture; a click applies it at once. */
function LookCards({ look, onLook }: Pick<Appearance, "look" | "onLook">) {
  const id = useId();
  const words = { classic: [t.lookClassic, t.lookClassicWhat], glass: [t.lookGlass, t.lookGlassWhat] };
  return (
    <div className="guide-tiers" role="radiogroup" aria-label={t.look}>
      {interfaces.map((name) => (
        <label key={name} className="guide-tier">
          <input type="radio" name={id} checked={name === look} onChange={() => onLook(name)} aria-labelledby={id + name} aria-describedby={id + name + "-what"} />
          <strong id={id + name}>{words[name][0]}</strong>
          <span id={id + name + "-what"}>{words[name][1]}</span>
          <span className={"look-mini " + name} aria-hidden="true">
            <i />
            <i />
            <i />
          </span>
        </label>
      ))}
    </div>
  );
}

interface WelcomeProps extends Appearance {
  /** Changing the language loads the page anew: only a guide that is not done yet opens again by itself. */
  first: boolean;
  onNext: () => void;
  onSkip: () => void;
}

/** The guide's first step: how the panel looks. */
export function WelcomeDialog({ first, onNext, onSkip, theme, onTheme, look, onLook }: WelcomeProps) {
  return (
    <Modal title={t.welcomeTitle} onClose={onSkip} wide>
      <p>{t.welcomeIntro}</p>
      <div className="look-choices">
        {first && (
          <label>
            {t.language}
            <select value={language} onChange={(e) => setLanguage(e.target.value as Language)}>
              {Object.entries(languages).map(([value, { name }]) => (
                <option key={value} value={value} lang={value}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          {t.theme}
          <select value={theme} onChange={(e) => onTheme(e.target.value as Theme)}>
            {themes.map((name) => (
              <option key={name} value={name}>
                {t[name]}
              </option>
            ))}
          </select>
        </label>
      </div>
      <LookCards look={look} onLook={onLook} />
      <p className="look-later">{t.lookLater}</p>
      <div className="buttons guide-foot">
        <button type="button" onClick={onSkip}>
          {t.guideSkip}
        </button>
        <button type="button" className="primary" onClick={onNext}>
          {t.guideNext}
        </button>
      </div>
    </Modal>
  );
}

interface NewsProps extends Pick<Appearance, "look" | "onLook"> {
  onGuide: () => void;
  onClose: () => void;
}

/** Once after the update that brought the new design, for accounts that knew the panel before. */
export function LookNews({ look, onLook, onGuide, onClose }: NewsProps) {
  return (
    <Modal title={t.lookNewsTitle} onClose={onClose} wide>
      <p>{t.lookNewsIntro}</p>
      <ul className="look-news">
        <li>{t.lookNewsOverview}</li>
        <li>{t.lookNewsSettings}</li>
        <li>{t.lookNewsSide}</li>
      </ul>
      <LookCards look={look} onLook={onLook} />
      <p className="look-later">{t.lookLater}</p>
      <div className="buttons guide-foot">
        <button type="button" onClick={onGuide}>
          {t.guideMenu}
        </button>
        <button type="button" className="primary" onClick={onClose}>
          {t.lookNewsDone}
        </button>
      </div>
    </Modal>
  );
}
