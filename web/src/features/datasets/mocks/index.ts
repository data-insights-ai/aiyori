// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The data sets' part of the mock server, with the first writes that wait.
import { dataSetHandlers } from './dataSets';
import { policyHandlers } from './policy';
import { resetDataSets } from './state';
import './proposals';

export const handlers = [...dataSetHandlers, ...policyHandlers];
export const reset = resetDataSets;
