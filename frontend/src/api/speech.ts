// Copyright (c) 2026 WorkMesh. 保留所有权利。
import {apiClient} from './client'
export type SpeechEngine = 'nls' | 'dashscope'
export type SpeechProvider = 'aliyun' | 'volcengine'
export type SpeechKind = 'asr' | 'tts'
export type SpeechMode = 'realtime' | 'single'

export interface SpeechAccount {
 engine?: SpeechEngine
 id: number
 name: string
 provider: SpeechProvider
 kinds: SpeechKind[]
 status: string
 workspace_id?: string
 version: string
}

export interface SpeechAccountInput {
 engine?: SpeechEngine
 name: string
 provider: SpeechProvider
 kind: SpeechKind
 api_key?: string
 app_key?: string
 access_key_id?: string
 access_key_secret?: string
 workspace_id?: string
 expected_version?: string
}

export interface SpeechModel {
 engine?: SpeechEngine; default?: boolean
 id:string;label:string;kind:SpeechKind;provider:SpeechProvider;accountId:number;accountIds?:number[]
 mode?:SpeechMode;upstreamModel:string;resourceId:string;region:string;groups:number[];languages:string[];voices:string[]
 usdPerUnit:number|null;pointsPerMinute?:number;minimumBillableSeconds?:number;unit:'seconds'|'characters';version:string;enabled:boolean
}
export interface SpeechBill {id:string;model:string;feature:string;priceVersion:string;state:string;createdAt:string;quantity:number;unit?:'seconds'|'characters';actualSeconds?:number;billableSeconds?:number;points:number;pending:number;uncertain?:number;billingState?:string}
export interface SpeechReconciliationRow {id:string;sessionId:string;providerRequestId:string;provider:string;model:string;quantity:number;unit:string;updatedAt:string}
export const speechAPI={
 async accounts(params: {page: number; provider?: SpeechProvider; kind?: SpeechKind; search?: string; active?: boolean}, signal?: AbortSignal) {
  return (await apiClient.get<{items: SpeechAccount[]; hasMore: boolean}>('/admin/speech/accounts', {params, signal})).data
 },
 async candidates(params: {page: number; provider: SpeechProvider; kind: SpeechKind; engine?: SpeechEngine}, signal?: AbortSignal) {
  return (await apiClient.get<{items: SpeechAccount[]; hasMore: boolean}>('/admin/speech/accounts', {params: {...params, candidates: true}, signal})).data
 },
 async boundAccounts(ids: number[], signal?: AbortSignal) {
  return (await apiClient.get<{items: SpeechAccount[]}>('/admin/speech/accounts', {params: {ids: ids.join(',')}, signal})).data.items
 },
 async saveAccount(input: SpeechAccountInput, idempotencyKey: string, id?: number) {
  const config = {headers: {'Idempotency-Key': idempotencyKey}}
  return id === undefined
   ? (await apiClient.post<SpeechAccount>('/admin/speech/accounts', input, config)).data
   : (await apiClient.put<SpeechAccount>('/admin/speech/accounts/' + id, input, config)).data
 },
 async config(){return (await apiClient.get<{items:SpeechModel[];version:string}>('/admin/speech/models')).data},
 async save(items:SpeechModel[],expectedVersion:string){return (await apiClient.put<{version:string}>('/admin/speech/models',{items,expectedVersion})).data},
 async reconciliation(cursor=''){return (await apiClient.get<{items:SpeechReconciliationRow[];nextCursor:string}>('/admin/speech/reconciliation',{params:{cursor}})).data},
 async reconcile(id:string,input:{decision:'settled'|'released';quantity:number;evidence:string}){return (await apiClient.post('/admin/speech/meters/'+encodeURIComponent(id)+'/reconcile',input)).data},
 async bills(cursor=''){return (await apiClient.get<{items:SpeechBill[];nextCursor:string}>('/user/speech-history',{params:{cursor}})).data}
}
