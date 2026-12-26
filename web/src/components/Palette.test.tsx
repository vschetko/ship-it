// Spec 0006 item 17: when a press on a palette block is a click, a drag, or neither.
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { sampleLinear } from '../testdata/levels';
import { Palette } from './Palette';

function show() {
  const onPlace = vi.fn();
  const onDrop = vi.fn();
  const { container } = render(
    <Palette level={sampleLinear} placed={new Set()} onPlace={onPlace} onDrop={onDrop} />,
  );
  const lint = screen.getByRole('button', { name: /^Lint/ });
  const ghost = () => container.querySelector('.palette-ghost');
  return { onPlace, onDrop, lint, ghost };
}

const at = (x: number, y: number, buttons = 1) => ({ clientX: x, clientY: y, buttons, button: 0 });
/** The click a browser fires when a mouse button is pressed and released on one element. */
const mouseClick = (element: Element) => fireEvent.click(element, { detail: 1 });

describe('Palette', () => {
  it('drops a dragged block where it is let go', () => {
    const { onPlace, onDrop, lint, ghost } = show();
    fireEvent.pointerDown(lint, at(10, 10));
    fireEvent.pointerMove(window, at(300, 200));
    expect(ghost()).toBeInTheDocument();
    fireEvent.pointerUp(window, at(300, 200, 0));
    expect(onDrop.mock.calls).toEqual([['lint', { x: 300, y: 200 }]]);
    expect(onPlace).not.toHaveBeenCalled();
    expect(ghost()).not.toBeInTheDocument();
  });

  it('places nothing when a drag ends back on its button', () => {
    const { onPlace, lint } = show();
    fireEvent.pointerDown(lint, at(10, 10));
    fireEvent.pointerMove(window, at(300, 200));
    fireEvent.pointerMove(window, at(12, 10));
    fireEvent.pointerUp(lint, at(12, 10, 0));
    mouseClick(lint);
    expect(onPlace).not.toHaveBeenCalled();
    // The next click, and Enter (a click without a pointer), place it as usual.
    fireEvent.click(lint);
    fireEvent.pointerDown(lint, at(10, 10));
    fireEvent.pointerUp(lint, at(10, 10, 0));
    mouseClick(lint);
    expect(onPlace).toHaveBeenCalledTimes(2);
  });

  it('places nothing when Escape cancels a drag', () => {
    const { onPlace, onDrop, lint, ghost } = show();
    fireEvent.pointerDown(lint, at(10, 10));
    fireEvent.pointerMove(window, at(300, 200));
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(ghost()).not.toBeInTheDocument();
    fireEvent.pointerUp(lint, at(12, 10, 0));
    mouseClick(lint);
    expect(onPlace).not.toHaveBeenCalled();
    expect(onDrop).not.toHaveBeenCalled();
  });

  it('starts no drag from a Ctrl+click', () => {
    const { lint, ghost } = show();
    fireEvent.pointerDown(lint, { ...at(10, 10), ctrlKey: true });
    fireEvent.pointerMove(window, at(300, 200));
    expect(ghost()).not.toBeInTheDocument();
  });

  it('lets go when the button was released unseen', () => {
    const { onDrop, lint, ghost } = show();
    fireEvent.pointerDown(lint, at(10, 10));
    fireEvent.pointerMove(window, at(300, 200));
    fireEvent.pointerMove(window, at(310, 200, 0));
    expect(ghost()).not.toBeInTheDocument();
    fireEvent.pointerUp(window, at(310, 200, 0));
    expect(onDrop).not.toHaveBeenCalled();
  });
});
