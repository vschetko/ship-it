// The level list (spec 0005 item 33, spec 0006 item 13).
import type { Level } from '../api/client';

interface Props {
  levels: Level[];
  /** Opens the level's pipeline editor. */
  onStart: (levelId: string) => void;
}

export function LevelList({ levels, onStart }: Props) {
  return (
    <ul className="levels">
      {levels.map((level) => (
        <li key={level.id} className="level">
          <h2>{level.name}</h2>
          <p>{level.brief}</p>
          <p className="level-facts">
            {level.runMinutes} minutes · {level.runners} runners
          </p>
          <button type="button" onClick={() => onStart(level.id)}>
            Play {level.name}
          </button>
        </li>
      ))}
    </ul>
  );
}
