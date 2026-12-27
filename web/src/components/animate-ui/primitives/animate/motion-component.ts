import type * as React from 'react';
import { motion, isMotionComponent } from 'motion/react';

const domComponents = new Map<string, React.ElementType>();
const customComponents = new WeakMap<object, React.ElementType>();

// 同一子组件始终复用同一个 Motion 包装类型，避免 Slot 更新时重新挂载。
export function getMotionComponent(type: React.ElementType): React.ElementType {
  if (isMotionComponent(type)) return type;
  if (typeof type === 'string') {
    let component = domComponents.get(type);
    if (!component) {
      component = motion.create(type);
      domComponents.set(type, component);
    }
    return component;
  }
  let component = customComponents.get(type);
  if (!component) {
    component = motion.create(type);
    customComponents.set(type, component);
  }
  return component;
}
