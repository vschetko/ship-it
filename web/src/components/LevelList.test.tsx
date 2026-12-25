// Spec 0005 items 33 and 34: the level list.
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { levels } from '../api/testdata/fetch';
import { LevelList } from './LevelList';

describe('LevelList', () => {
  it('has a Play button for each level that starts it', () => {
    const onStart = vi.fn();
    render(<LevelList levels={levels} onStart={onStart} />);
    expect(screen.getByRole('button', { name: 'Play sample-linear' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Play sample-parallel' }));
    expect(onStart.mock.calls).toEqual([['sample-parallel']]);
  });
});
