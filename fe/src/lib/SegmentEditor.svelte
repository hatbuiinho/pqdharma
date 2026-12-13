<script lang="ts">
 import { onDestroy } from 'svelte';
 import { formatPrecise, type Segment } from './player';
 let {recordingId,segment,busy,revision,onqueued,onlisten}=$props<{recordingId:string;segment:Segment;busy:boolean;revision:number;onqueued:()=>void;onlisten:()=>void}>();
 const estimated=$derived(segment.tokens.filter((token:Segment['tokens'][number])=>token.endEstimated));
 let sentenceMode=$state(false),first=$state(0),last=$state(0),previewing=$state(false),previewURL=$state('');
 let speech=$state<{language:string;voice:string;speed:number}|null>(null);
 let previewAudio=$state<HTMLAudioElement>();
 function clearPreview(){previewAudio?.pause();if(previewURL)URL.revokeObjectURL(previewURL);previewURL=''}
 onDestroy(clearPreview);
 function chooseWord(index:number){
  clearPreview();first=index;last=index;
  while(first>0&&!/[.!?…。！？][”’"')\]]*$/.test(segment.tokens[first-1].text))first--;
  while(last<segment.tokens.length-1&&!/[.!?…。！？][”’"')\]]*$/.test(segment.tokens[last].text))last++;
  text=segment.tokens.slice(first,last+1).map((t:Segment['tokens'][number])=>t.text).join(' ');error='';
 }
 async function openSentence(){
  error='';saving=true;
  try{
   const r=await fetch(`/api/recordings/${encodeURIComponent(recordingId)}/audio-source`,{cache:'no-store'});
   if(!r.ok)throw new Error(await r.text());
   const {spec}=await r.json();
   // Source turns and transcript segments have the same order.
   const tr=await fetch(`/api/recordings/${encodeURIComponent(recordingId)}/transcript`,{cache:'no-store'});
   if(!tr.ok)throw new Error('Không tải được lời.');
   const data=await tr.json();if((data.revision??0)!==revision)throw new Error('Lời đã thay đổi; hãy tải lại.');
   const index=data.segments.findIndex((s:Segment)=>s.id===segment.id);
   const turn=spec.turns[index];if(!turn)throw new Error('Nội dung nguồn không khớp.');
   speech={language:spec.language,voice:spec.voices[turn.speaker],speed:spec.speed};
   sentenceMode=true;editing=true;chooseWord(0);
  }catch(e){error=e instanceof Error?e.message:'Không tải được giọng đọc.'}finally{saving=false}
 }
 async function previewSentence(){
  if(!speech)return;clearPreview();previewing=true;error='';
  try{
   const r=await fetch('/api/pdf/speech-preview',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...speech,text,fullText:true})});
   if(!r.ok)throw new Error(await r.text());previewURL=URL.createObjectURL(await r.blob());
  }catch(e){error=e instanceof Error?e.message:'Không nghe thử được.'}finally{previewing=false}
 }
 let editing=$state(false),text=$state(''),saving=$state(false),error=$state('');
 async function submit(){
  saving=true;error='';
  try{const r=await fetch(`/api/recordings/${encodeURIComponent(recordingId)}/segments/${encodeURIComponent(segment.id)}`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({text,revision,...(sentenceMode?{resynthesize:true,firstToken:first,lastToken:last}:{})})});if(!r.ok)throw new Error(await r.text());clearPreview();editing=false;onqueued()}
  catch(e){error=e instanceof Error?e.message:'Không lưu được đoạn lời.'}finally{saving=false}
 }
</script>
{#if editing}
 <div class="segment-editor">
  {#if sentenceMode}
   <p class="text-sm">Bấm từ bị sai để chọn câu chứa từ đó, rồi sửa nội dung bên dưới.</p>
   <button type="button" class="edit-link" disabled={saving||previewing} onclick={()=>{clearPreview();first=0;last=segment.tokens.length-1;text=segment.text;error=''}}>Chọn cả đoạn</button>
   <div class="sentence-word-picker">{#each segment.tokens as token,i}<button type="button" class="outline-btn" class:chosen-word={i>=first&&i<=last} disabled={saving||previewing} onclick={()=>chooseWord(i)}>{token.text}</button>{/each}</div>
  {/if}
  <label for={`edit-${segment.id}`}>{sentenceMode?'Sửa câu cần tạo lại audio':'Sửa lời đoạn này'}</label>
  <textarea id={`edit-${segment.id}`} bind:value={text} maxlength={4000} rows={3} disabled={saving||previewing} oninput={clearPreview}></textarea>
  <p class="text-xs text-stone-500">{sentenceMode?'Chỉ câu được chọn sẽ được tạo giọng lại. Audio mới và lời sẽ được áp dụng khi xử lý xong.':'Lưu sẽ căn lại thời gian và tạo IPA cho đoạn này. Bản đang nghe được giữ đến khi xử lý xong.'}</p>
  {#if previewURL}<audio bind:this={previewAudio} src={previewURL} controls autoplay></audio>{/if}
  {#if error}<p role="alert" class="text-sm text-red-800">{error}</p>{/if}
  <div class="practice-actions"><button class="outline-btn" onclick={onlisten} disabled={saving}>Nghe đoạn</button><button class="primary-btn" onclick={submit} disabled={saving||previewing||busy||!text.trim()||text.trim()===(sentenceMode?segment.tokens.slice(first,last+1).map((t:Segment['tokens'][number])=>t.text).join(' '):segment.text)}>{saving?'Đang lưu…':sentenceMode?'Tạo lại câu này':'Lưu & căn lại'}</button>{#if sentenceMode}<button class="outline-btn" onclick={previewSentence} disabled={saving||previewing||busy||!text.trim()}>{previewing?'Đang tạo giọng thử…':'Nghe thử câu đã sửa'}</button>{/if}<button class="outline-btn" onclick={()=>{clearPreview();editing=false}} disabled={saving||previewing}>Hủy</button></div>
 </div>
{:else}
 <button class="edit-link" disabled={busy||saving} onclick={()=>{sentenceMode=false;text=segment.text;error='';editing=true}}>Sửa lời</button>
 <button class="edit-link" disabled={busy||saving} onclick={openSentence}>{saving?'Đang tải…':'Sửa từ & tạo lại câu'}</button>
 {#if error}<p role="alert" class="text-sm text-red-800">{error}</p>{/if}
{/if}

{#if estimated.length}
 <details class="timing-details">
  <summary>Mốc thời gian ước lượng · {estimated.length} từ/cụm</summary>
  <p>Những từ/cụm này cần nghe lại để kiểm tra thời gian.</p>
  <ul>{#each estimated as token (token.id)}<li><span>{token.text}</span><span>{formatPrecise(token.startMs)} — {formatPrecise(token.endMs)}</span></li>{/each}</ul>
 </details>
{/if}

<style>
.sentence-word-picker{display:flex;flex-wrap:wrap;gap:.3rem;margin:.6rem 0}.sentence-word-picker button{padding:.25rem .45rem}.chosen-word{background:#e7e5d4;border-color:#78704b}
</style>
