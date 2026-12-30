#!/usr/bin/env python3
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
"""Carry the pinned upstream Cloud Run VolumeMount type and mapper."""
from pathlib import Path
import re

root = Path(__file__).resolve().parent.parent
upstream = root / 'third_party/k8s-config-connector'


def block(text, expression):
    match = re.search(expression, text, re.MULTILINE | re.DOTALL)
    if not match:
        raise SystemExit(f'upstream or copied source lacks {expression}')
    return match.group(0)


def replace(destination, source, expression, transform=lambda value: value):
    old = destination.read_text()
    new = transform(block(source.read_text(), expression))
    pattern = re.compile(expression, re.MULTILINE | re.DOTALL)
    result, count = pattern.subn(lambda _: new, old)
    if count != 1:
        raise SystemExit(f'expected one match in {destination}; found {count}')
    if result != old:
        destination.write_text(result)


replace(root / 'apis/run/v1beta1/types.generated.go',
        upstream / 'apis/run/v1alpha1/types.generated.go',
        r'^type VolumeMount struct \{.*?^\}')
for name in ('VolumeMount_v1alpha1_FromProto', 'VolumeMount_v1alpha1_ToProto'):
    replace(root / 'pkg/controller/direct/run/mapper.generated.go',
            upstream / 'pkg/controller/direct/run/mapper.generated.go',
            r'^func ' + name + r'\(.*?^\}',
            lambda value: value.replace('krmrunv1alpha1.', 'krmrunv1beta1.'))
