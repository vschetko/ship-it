// The level list (spec 0005 items 33, 34).
import type { Level } from '../api/client';

interface Props {
  levels: Level[];
  onStart: (levelId: string) => void;
  /** The level being started, whose button is disabled meanwhile. */
  starting?: string | null;
}

export function LevelList({ levels, onStart, starting = null }: Props) {
  return (
    <ul className="levels">
      {levels.map((level) => (
        <li key={level.id} className="level">
          <h2>{level.name}</h2>
          <p>{level.brief}</p>
          <p className="level-facts">
            {level.runMinutes} minutes · {level.runners} runners
          </p>
          <button type="button" disabled={starting !== null} onClick={() => onStart(level.id)}>
            Play {level.name}
          </button>
        </li>
      ))}
    </ul>
  );
}
