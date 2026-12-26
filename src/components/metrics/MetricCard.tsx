import { Column, Row, Text } from '@umami/react-zen';
import { useSpring, useTransform } from 'motion/react';
import { useEffect } from 'react';
import { AnimatedDiv } from '@/components/common/AnimatedDiv';
import { useReducedMotion } from '@/components/hooks/useReducedMotion';
import { ChangeLabel } from './ChangeLabel';

interface MetricCardProps {
  value: number;
  change: number;
  label: string;
  reverseColors?: boolean;
  formatValue: (n: number) => string;
}

export const MetricCard = ({
  value = 0,
  change = 0,
  label,
  reverseColors = false,
  formatValue,
}: MetricCardProps) => {
  const reducedMotion = useReducedMotion();
  const diff = value - change;
  const pct = diff !== 0 ? ((value - diff) / diff) * 100 : value !== 0 ? 100 : 0;
  const x = Number(value) || 0;
  const p = Number(pct) || 0;
  const xSpring = useSpring(0, { stiffness: 170, damping: 26 });
  const pctSpring = useSpring(0, { stiffness: 170, damping: 26 });
  const valueText = useTransform(xSpring, n => formatValue(n));
  const pctText = useTransform(pctSpring, n => `${Math.abs(~~n)}%`);

  useEffect(() => {
    if (reducedMotion) xSpring.jump(x);
    else xSpring.set(x);
  }, [x, xSpring, reducedMotion]);

  useEffect(() => {
    if (reducedMotion) pctSpring.jump(p);
    else pctSpring.set(p);
  }, [p, pctSpring, reducedMotion]);

  return (
    <Column justifyContent="center" paddingX="6" paddingY="4" gap="2">
      <Row justifyContent="space-between" alignItems="center">
        <Text weight="bold" wrap="nowrap">
          {label}
        </Text>
      </Row>
      <Text size="4xl" weight="bold" wrap="nowrap">
        <AnimatedDiv title={value?.toString()}>
          {reducedMotion ? formatValue(x) : valueText}
        </AnimatedDiv>
      </Text>
      <ChangeLabel value={change} title={formatValue(change)} reverseColors={reverseColors}>
        <AnimatedDiv>{reducedMotion ? `${Math.abs(~~p)}%` : pctText}</AnimatedDiv>
      </ChangeLabel>
    </Column>
  );
};
