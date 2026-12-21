// Copyright (c) 2026 WorkMesh. 保留所有权利。
import type {SpeechMode, SpeechModel} from './speech'

export const defaultSpeechMinimum = 6
export const defaultSpeechMinutePoints = 1000
export const maxSpeechSupplierAccounts = 20

export function supplierAccountIds(model: SpeechModel) {
 return model.accountIds?.length ? model.accountIds : [model.accountId]
}

export function speechMode(model: SpeechModel): SpeechMode {
  return model.mode ?? (model.kind === 'asr' ? 'realtime' : 'single')
}
export function validateSpeechModels(models:SpeechModel[],previous:SpeechModel[]):{index:number;key:string}|undefined{
 const ids=new Set<string>()
 const defaults=new Set<string>()
 for(const [index,m]of models.entries()){
  const fail=(key:string)=>({index,key})
  if(!m.id.trim()||m.id.length>100||ids.has(m.id)||!m.label.trim()||m.label.length>100||!m.version.trim()||m.version.length>100)return fail('configRequired')
  const accounts = supplierAccountIds(m)
  if (accounts.length > maxSpeechSupplierAccounts || accounts[0] !== m.accountId ||
      accounts.some(id => !Number.isSafeInteger(id) || id <= 0) ||
      new Set(accounts).size !== accounts.length) return fail('configAccount')
  ids.add(m.id)
  if (m.default) {
   const capability = m.kind + ':' + speechMode(m)
   if (!m.enabled || defaults.has(capability)) return fail('configDefault')
   defaults.add(capability)
  }
  if (m.pointsPerMinute !== undefined) {
   const minimum = m.minimumBillableSeconds ?? defaultSpeechMinimum
   if (!Number.isFinite(m.pointsPerMinute) || m.pointsPerMinute < 0 || m.usdPerUnit !== null || m.unit !== 'seconds') return fail('configPrice')
   if (!Number.isSafeInteger(minimum) || minimum < 0) return fail('configMinimum')
  } else if (typeof m.usdPerUnit !== 'number' || !Number.isFinite(m.usdPerUnit) || m.usdPerUnit < 0) {
   return fail('configPrice')
  }
  if(!m.groups.length||m.groups.length>100||m.groups.some(v=>!Number.isSafeInteger(v)||v<=0))return fail('configGroups')
  if(m.languages.length>100||m.voices.length>100||[...m.languages,...m.voices].some(v=>!v||v.length>100))return fail('configLanguage')
  if (m.kind === 'asr') {
   const allowedLanguages = m.provider === 'volcengine' || m.engine === 'dashscope' ? ['auto'] : ['zh-CN', 'en-US']
   if (m.languages.length !== 1 || !allowedLanguages.includes(m.languages[0])) return fail('configLanguage')
  }
  if (m.engine && (m.provider !== 'aliyun' || m.kind !== 'asr' || !['dashscope', 'nls'].includes(m.engine))) return fail('configRegion')
  if (m.provider === 'aliyun') {
   const expectedRegion = m.kind === 'asr' && m.engine !== 'dashscope' ? 'cn-shanghai' : 'cn-beijing'
   if (m.region !== expectedRegion) return fail('configRegion')
   if (m.engine === 'dashscope' && !['qwen-audio-3.1-asr-flash-streaming', 'fun-asr-realtime'].includes(m.upstreamModel)) return fail('configRegion')
   if (m.kind === 'tts' && !m.upstreamModel.trim()) return fail('configRegion')
  }
  if (m.provider === 'volcengine' && !m.resourceId.trim()) return fail('configRegion')
  if(m.kind==='tts'&&!m.voices.length)return fail('configVoices')
  const before=previous.find(v=>v.id===m.id)
  const priced=(v:SpeechModel)=>JSON.stringify([
   v.id, v.version, v.provider, v.kind, speechMode(v), v.region, v.resourceId, v.upstreamModel,
   v.engine, v.unit, v.usdPerUnit, v.pointsPerMinute,
   v.pointsPerMinute === undefined ? undefined : v.minimumBillableSeconds ?? defaultSpeechMinimum,
   v.languages, v.voices,
  ])
  if(before&&m.version===before.version&&priced(before)!==priced(m))return fail('configVersion')
 }
}
