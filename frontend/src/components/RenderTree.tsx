import { useMemo, useState } from 'react';
interface Item { name:string; kind:number }
interface Group { name:string; id:string; children:(Group|number)[]; last:number }
function hierarchy(items:Item[]) {
  const root:Group={name:'',id:'root',children:[],last:0};
  let stack=[root];
  items.forEach((event,index)=>{
    const parts=event.name.split('/').filter(Boolean);
    let depth=0;
    while(depth<parts.length && stack[depth+1]?.name===parts[depth]) depth++;
    stack=stack.slice(0,depth+1);
    if(event.kind===28)return;
    for(;depth<parts.length;depth++) {
      const group:Group={name:parts[depth],id:`${index}-${depth}`,children:[],last:index};
      stack[depth].children.push(group);stack.push(group);
    }
    stack[stack.length-1].children.push(index);
    for(const group of stack)group.last=index;
  });
  return root;
}
export function RenderTree({items,limit,filter,typeName,select}:{items:Item[];limit:number;filter:string;typeName:(e:Item)=>string;select:(n:number)=>void}) {
 const tree=useMemo(()=>hierarchy(items),[items]);const [closed,setClosed]=useState<Set<string>>(new Set());
 const query=filter.trim().toLowerCase();
 function render(node:Group|number):React.ReactNode {
   if(typeof node==='number') {const e=items[node];if(query && !(e.name+' '+typeName(e)).toLowerCase().includes(query))return null;
     return <li key={node}><button aria-label={`${typeName(e)} ${e.name}`} aria-pressed={node+1===limit} onClick={()=>select(node+1)}>{typeName(e)} <small>#{node+1}</small></button></li>;}
   const open=query!=='' || !closed.has(node.id);
   const children=open?node.children.map(render).filter(Boolean):[];
   if(query && !children.length)return null;
   return <li key={node.id}><button className="fd-group" aria-expanded={open} onClick={()=>setClosed(old=>{const next=new Set(old);if(next.has(node.id))next.delete(node.id);else next.add(node.id);return next;})}>{open?'▾':'▸'} {node.name}</button>{open && <ul>{children}</ul>}</li>;
 }
 return <ul className="fd-tree" aria-label="事件层级树">{tree.children.map(render)}</ul>;
}
