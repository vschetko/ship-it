// One connection of the pipeline editor (spec 0006 items 18, 25).
import { BaseEdge, getBezierPath, type EdgeProps } from '@xyflow/react';

export function ConnectionEdge(props: EdgeProps) {
  const [path, x, y] = getBezierPath(props);
  const bad = Boolean(props.data?.problem);
  return (
    <>
      <BaseEdge path={path} markerEnd={props.markerEnd} />
      {bad && (
        <g role="img" aria-label="Problem" className="editor-edge-icon">
          <circle cx={x} cy={y} r={11} />
          <text x={x} y={y} textAnchor="middle" dominantBaseline="central">
            ⚠
          </text>
        </g>
      )}
    </>
  );
}
