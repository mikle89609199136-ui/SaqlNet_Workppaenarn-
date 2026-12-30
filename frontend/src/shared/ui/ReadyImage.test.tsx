import { fireEvent, render } from '@testing-library/react';
import { it, expect, vi } from 'vitest';
import { ReadyImage } from './ReadyImage';

it('показывает только загруженное фото и сбрасывает видимость при смене адреса', () => {
  const error = vi.fn();
  const { container, rerender } = render(<ReadyImage alt="" src="/one.jpg" />);
  const first = container.querySelector('img')!;
  expect(first).toHaveAttribute('data-ready', 'false');
  fireEvent.load(first);
  expect(first).toHaveAttribute('data-ready', 'true');
  rerender(<ReadyImage alt="" src="/two.jpg" onError={error} />);
  const second = container.querySelector('img')!;
  expect(second).toHaveAttribute('data-ready', 'false');
  fireEvent.error(second);
  expect(error).toHaveBeenCalledOnce();
  expect(second).toHaveAttribute('data-ready', 'false');
});
