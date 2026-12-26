// One node of the pipeline editor: Commit or a block (spec 0006 items 14, 18, 25).
import { Handle, Position, type NodeProps } from '@xyflow/react';
import { nodeName, START } from '../blocks';

export function BlockNode({ id, data }: NodeProps) {
  const name = nodeName(id);
  return (
    <div className={data.problem ? 'editor-node editor-node-bad' : 'editor-node'}>
      {/* Nothing leads into Commit or out of Prod deploy, so they lack that handle. */}
      {id !== START && (
        <Handle type="target" position={Position.Left} aria-label={`Connect to ${name}`} />
      )}
      {Boolean(data.problem) && (
        <span role="img" aria-label="Problem">
          ⚠
        </span>
      )}
      <span>{name}</span>
      {id !== 'prod' && (
        <Handle type="source" position={Position.Right} aria-label={`Connect from ${name}`} />
      )}
    </div>
  );
}
