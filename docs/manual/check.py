import re,glob,subprocess,sys,os,shutil
mods=['base64','conv','hash','heap','http','json','math','net','os','random','strings','text','time']
n=0;bad=0;tot=0
for f in sorted(glob.glob('md/*.md')):
    for m in re.finditer(r'^```cgr\n(.*?)^```', open(f).read(), re.S|re.M):
        src=m.group(1); tot+=1; n+=1
        decl=[];stmt=[];mode=None
        for ln in src.split('\n'):
            if mode=='decl':
                decl.append(ln)
                if ln.startswith('}') or ln.startswith(')'): mode=None
                continue
            if re.match(r'(type|func|const|import)\b',ln):
                decl.append(ln)
                if ln.rstrip().endswith('{') or ln.rstrip().endswith('('): mode='decl'
            else: stmt.append('\t'+ln)
        imps=''.join(f'import "{x}"\n' for x in mods if re.search(r'\b'+x+r'\.',src) and not re.search(r'import "'+x,src))
        has_main=any(l.startswith('func main') for l in decl)
        body='\n'.join(decl)+('\n' if has_main and not any(s.strip() for s in stmt) else '\nfunc main() {\n'+'\n'.join(stmt)+'\n}\n')
        p=f'check/s{n}.cgr'; open(p,'w').write(imps+body)
        r=subprocess.run([os.environ.get('CGRC') or shutil.which('cgrc') or 'cgrc','-check',p],capture_output=True,text=True)
        if r.returncode: bad+=1; print('==',f,p); print((r.stdout+r.stderr)[:600])
print(tot,bad)
